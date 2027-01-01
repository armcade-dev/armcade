package emulators

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/armcade-dev/armcade/internal/errs"
	"github.com/armcade-dev/armcade/internal/systems"
)

// bananaPrepareRoom is the room preparing a game needs in the user's home: the packer's work folder, kept beside
// the pack (up to 5 GB), the new pack while the old one is still there (two of up to 0.4 GB) and, on first use, the
// pack tools (about 1 GB), rounded up so the device is not left full.
const bananaPrepareRoom = 8 << 30

// bananaFailureLines is how many of the last lines of a log a prepare_failed message carries, as the AppImage's own.
const bananaFailureLines = 6

// bananaNameID finds the title ID the AppImage reads in a game file's name: 16 hexadecimal digits in square
// brackets, the last ones.
var bananaNameID = regexp.MustCompile(`.*\[([0-9A-Fa-f]{16})\]`)

// Prepared returns the game's pack folder.
func (b bananaProgram) Prepared(home Home, game systems.File) string {
	pack, _ := b.pack(home, game.Identity)
	return pack
}

// GeneratedFiles are a game's pack, the packer's work folder beside it, which the next prepare of the game
// starts from, the packer's log and the stages killed prepares left. A game without a title ID has none: its pack would be the folder of them all.
func (b bananaProgram) GeneratedFiles(home Home, game systems.File) []string {
	pack, id := b.pack(home, game.Identity)
	if id == "" || !slices.Contains(b.formats, game.Format) {
		return nil
	}
	stages := PrepareFiles{Final: pack, Stages: bananaStages(pack)}.StageDirs()
	files := []string{pack, pack + "-work", filepath.Join(b.packer(home), "prepare-"+strings.ToUpper(id)+".log")}
	if b.imports(game.Format) {
		files = append(files, b.imported(home, id)...)
	}
	return append(files, stages...)
}

// bananaStages is what the paths of the stages of pack start with: the folders the launcher makes a new one in
// (linux/appimage/pack_swap.py), which one that is killed leaves behind.
func bananaStages(pack string) string {
	return filepath.Join(filepath.Dir(pack), "."+filepath.Base(pack)+"-prepare-")
}

// packer is where the AppImage keeps its pack tools and the logs of its packer.
func (b bananaProgram) packer(home Home) string { return filepath.Join(home.Data, b.folder, "packer") }

// Preparation is the AppImage's own `--prepare <file>`, without a display so that it shows no dialog and answers
// its own questions. It refuses what the AppImage would of the game (a name without the title ID, no host for it),
// checked here so that each has its code. The launcher starts a packer, whose log tells the progress, and swaps
// the pack it made in a stage (bananaStages) for the one there was.
func (b bananaProgram) Preparation(r PrepareRequest) (Preparation, error) {
	game := r.Game
	pack, id := b.pack(r.Home, game.Identity)
	if id == "" {
		return Preparation{}, errs.New(errs.CodeGameUnidentified, errs.Params{"path": game.Path},
			"cannot tell which game this is, so it cannot be prepared: "+game.Path)
	}
	// The AppImage names the pack by the ID in the file's name: another one there would be another game's pack.
	// It reads it in a package itself.
	if m := bananaNameID.FindStringSubmatch(filepath.Base(game.Path)); !b.imports(game.Format) &&
		(m == nil || !strings.EqualFold(m[1], id)) {
		return Preparation{}, errs.New(errs.CodeGameNameInvalid, errs.Params{"path": game.Path, "title_id": id},
			fmt.Sprintf("%s prepares a game from a file with its title ID in its name ([%s]): %s", b.name, id, game.Path))
	}
	if !bananaHost(r.Executable, id) {
		return Preparation{}, b.unsupported(game.Path, id)
	}
	if wrong := b.versionUnsupported(game, r.Executable, id); wrong != nil {
		return Preparation{}, wrong
	}
	unlogged := PrepareStepTools // before the packer, only the launcher's first-use setup prints
	if b.carriesPacker {
		unlogged = ""
	}
	logged, room, files := PrepareStepCode, int64(bananaPrepareRoom), []string{game.Path} // the packer starts by rewriting
	if b.imports(game.Format) {
		if missing := b.keysMissing(game, r.Home); missing != nil {
			return Preparation{}, missing
		}
		extras, err := b.importedWith(r, id)
		if err != nil {
			return Preparation{}, err
		}
		logged, files = PrepareStepImport, append(files, extras...)
		room += importRoom(files)
	}
	run := bananaRun{program: b, exe: r.Executable, game: game.Path, id: id, pack: pack, packer: b.packer(r.Home)}
	run.setup, _ = os.Stat(run.setupLog())
	run.log = filepath.Join(run.packer, "prepare-"+strings.ToUpper(id)+".log")
	return Preparation{
		Args:      append([]string{r.Executable, "--prepare"}, files...),
		Env:       bananaPrepareEnv(r, b.importEnv(r.Home)),
		Name:      b.name,
		Log:       run.log,
		Logged:    logged,
		Unlogged:  unlogged,
		Final:     pack,
		Stages:    bananaStages(pack),
		Room:      room,
		Home:      r.Home.User,
		Conflicts: bananaGame,
		Rival:     b.Rival,
		Progress: func() func(string) (PrepareProgress, bool) {
			return (&bananaLog{importing: logged == PrepareStepImport}).line
		},
		Result: run.result,
	}, nil
}

// bananaPrepareEnv is the launcher's environment: the caller's, with what a launch gives it (bananaEnv), the
// folders armcade looks in (the AppImage reads them from here), the program's own, and no display, which is what keeps it from showing
// dialogs.
func bananaPrepareEnv(r PrepareRequest, own []string) []string {
	set := append(bananaEnv(LaunchRequest{Executable: r.Executable}),
		"HOME="+r.Home.User, "XDG_CONFIG_HOME="+r.Home.Config, "XDG_DATA_HOME="+r.Home.Data)
	set = append(set, own...)
	drop := make([]string, 0, 2+len(set))
	drop = append(drop, "DISPLAY", "WAYLAND_DISPLAY")
	for _, kv := range set {
		key, _, _ := strings.Cut(kv, "=")
		drop = append(drop, key)
	}
	env := slices.DeleteFunc(slices.Clone(r.Environ), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		return slices.Contains(drop, key)
	})
	return append(env, set...)
}

// bananaHost reports whether the build that exe belongs to has a host it can run for the title id, as the AppImage
// asks ([ -x ]): one out of reach is none.
func bananaHost(exe, id string) bool {
	host, err := os.Stat(filepath.Join(filepath.Dir(exe), "usr", "bin", "nxhost_"+id))
	return err == nil && host.Mode()&0o111 != 0
}

func (b bananaProgram) SupportsGame(game systems.File, exe string) bool {
	_, id, _ := systems.SplitIdentity(game.Identity)
	return id == "" || bananaHost(exe, id)
}

func (b bananaProgram) unsupported(path, id string) *errs.Error {
	return errs.New(errs.CodeGameUnsupported, errs.Params{"path": path, "title_id": id},
		"the installed "+b.name+" runs no game "+id+": "+path)
}

// bananaGame reports whether exe, the file a process runs, is a game of a bananaProgram, of any build (the AppImage
// refuses to prepare beside one: both would not fit in memory): a host, usr/bin/nxhost_<title ID>, or usr/bin/nxhost,
// the one program the AppImage's hosts are links to, which is the file a game is then seen to run.
func bananaGame(exe string) bool {
	exe = strings.TrimSuffix(exe, " (deleted)") // a build replaced under its game: the kernel's mark
	name := filepath.Base(exe)
	return (name == "nxhost" || strings.HasPrefix(name, "nxhost_")) &&
		strings.HasSuffix(filepath.Dir(exe), filepath.Join("usr", "bin"))
}

// Rival reports whether a command line is a packer's, of any build.
func (b bananaProgram) Rival(args []string) bool {
	return slices.ContainsFunc(args, func(arg string) bool { return strings.Contains(arg, b.packerMark) })
}

// The packer's log lines that tell its steps apart.
const (
	bananaLogStage   = "stage: "
	bananaLogShaders = "stage: checking the shader library" // the code is rewritten: the shaders come next
	bananaLogKept    = "keep"                               // shaders taken from an older library, before the count
)

// bananaLogReading finds the stages that read the game's files for its shaders: the ones a profile names, or all
// of them. Their progress is the one that counts: listing the files, before, prints its own.
var bananaLogReading = regexp.MustCompile(`^stage: reading (the [0-9,.]+ files that hold shaders|every file of the game)`)

// bananaLog reads the lines of one run's packer log.
type bananaLog struct {
	importing bool    // it makes a NUP file of a package, before anything else
	reading   bool    // it reads the game's files for their shaders
	extract   float64 // how far this reading is: it does not go back, as the packer's workers tell out of order
}

// line returns the progress a line of the packer's log tells. Its code is rewritten until bananaLogShaders
// ("progress <done> <total> code" lines, from the packers that print them); then its shaders are looked for,
// "progress: <done>/<total>" lines (a percent after them, at times) while it reads the game's files; then
// translated, "progress <done> <total> <what>" lines, but for the ones that count something else (bananaLogKept).
func (l *bananaLog) line(line string) (PrepareProgress, bool) {
	if l.importing {
		if m := bananaLogImport.FindStringSubmatch(line); m != nil {
			return prepareProgress(PrepareStepImport, m[1], m[2])
		}
		if strings.Contains(line, bananaLogRewriting) {
			l.importing = false
			return PrepareProgress{Step: PrepareStepCode}, true
		}
	}
	if strings.HasPrefix(line, bananaLogStage) {
		l.reading = bananaLogReading.MatchString(line)
		if l.reading {
			l.extract = 0 // a second reading, of every file after the ones a profile named, starts over
		}
		if l.reading || strings.HasPrefix(line, bananaLogShaders) {
			return PrepareProgress{Step: PrepareStepExtract, Fraction: l.extract}, true
		}
		return PrepareProgress{}, false
	}
	w := strings.Fields(line)
	var step PrepareStep
	var done, total string
	switch {
	case len(w) >= 2 && w[0] == "progress:" && l.reading:
		step = PrepareStepExtract
		done, total, _ = strings.Cut(w[1], "/")
	case len(w) >= 3 && w[0] == "progress" && (len(w) == 3 || w[3] != bananaLogKept):
		step, done, total = PrepareStepShaders, w[1], w[2]
		if len(w) > 3 && w[3] == "code" {
			step = PrepareStepCode
		}
	default:
		return PrepareProgress{}, false
	}
	p, ok := prepareProgress(step, done, total)
	if ok && step == PrepareStepExtract {
		p.Fraction = max(p.Fraction, l.extract)
		l.extract = p.Fraction
	}
	return p, ok
}

// prepareProgress is step with done of total done, as a log writes them; none when they are no numbers.
func prepareProgress(step PrepareStep, done, total string) (PrepareProgress, bool) {
	d, err1 := strconv.ParseFloat(done, 64)
	t, err2 := strconv.ParseFloat(total, 64)
	if err1 != nil || err2 != nil || t <= 0 {
		return PrepareProgress{}, false
	}
	return PrepareProgress{Step: step, Fraction: min(max(d/t, 0), 1)}, true
}

// bananaRun is one run of the AppImage's --prepare, for telling how it ended.
type bananaRun struct {
	program bananaProgram
	exe     string
	game    string      // the game file
	id      string      // its title ID
	pack    string      // the pack's folder
	packer  string      // its packer folder
	log     string      // the packer's log
	setup   fs.FileInfo // the first-use setup's log as it was before the run, nil for none
}

func (r bananaRun) setupLog() string { return filepath.Join(r.packer, "setup.log") }

// setupWritten reports whether this run's first-use setup wrote its log: the launcher writes it only late in a
// setup, so one that failed before leaves an earlier run's, which says nothing of this one.
func (r bananaRun) setupWritten() bool {
	now, err := os.Stat(r.setupLog())
	return err == nil && (r.setup == nil || now.Size() != r.setup.Size() || !now.ModTime().Equal(r.setup.ModTime()))
}

// setupSays reports whether this run's first-use setup wrote text in its log.
func (r bananaRun) setupSays(text string) bool {
	return r.setupWritten() && fileSays(r.setupLog(), text)
}

// bananaSaysBusy is what the launcher refuses with beside a packer, its own or one started outside armcade.
const bananaSaysBusy = "A game is already being prepared."

// bananaSaysDownload is what the first-use setup writes in its log for a download it could not make.
const bananaSaysDownload = "download failed"

// result is the error of a launcher that ended, nil when it left the game's pack. One that ended badly: a download
// its first-use setup could not make (the launcher's own leaves download.err, the setup's are told in setup.log,
// when this run wrote it); a packer it found running; else prepare_failed with
// the last lines of the packer's log, or the launcher's own words when the packer never ran.
func (r bananaRun) result(o PrepareOutcome) *errs.Error {
	text := strings.TrimSpace(o.Stderr)
	switch {
	case o.Exit == nil:
		rows, found := bananaRows(filepath.Join(r.pack, "pack.tsv"), "\t")
		if !found || !strings.EqualFold(rows["title_id"], r.id) {
			return r.failed(o, "it left no pack of the game in "+r.pack)
		}
		return nil
	case !o.Logged && o.Printed && (notEmpty(filepath.Join(r.packer, "download.err")) ||
		r.setupSays(bananaSaysDownload)):
		return errs.New(errs.CodeDownloadFailed, errs.Params{"path": r.game},
			"cannot download "+r.program.name+"'s pack tools: "+text)
	case strings.Contains(text, bananaSaysBusy): // whatever log there is then is the other packer's
		return errs.New(errs.CodePrepareBusy, nil, "a game is already being prepared for "+r.program.name)
	}
	if o.Logged {
		if detail := bananaLastLines(r.log, bananaFailureLines); detail != "" {
			if m := bananaLogVersion.FindStringSubmatch(detail); m != nil {
				if held, err := strconv.Atoi(m[1]); err == nil {
					return r.program.versionError(r.game, r.id, held, r.program.gameVersions(r.exe, r.id))
				}
			}
			return r.failed(o, detail)
		}
	}
	if text != "" {
		return r.failed(o, text)
	}
	return r.failed(o, o.Exit.Error())
}

// failed is prepare_failed with detail. Its log is the packer's when it ran, the first-use setup's when that is
// what failed, and none when neither did.
func (r bananaRun) failed(o PrepareOutcome, detail string) *errs.Error {
	params := errs.Params{"path": r.game}
	switch {
	case o.Logged:
		params["log"] = r.log
	case o.Printed && r.setupWritten() && notEmpty(r.setupLog()):
		params["log"] = r.setupLog()
	}
	return errs.New(errs.CodePrepareFailed, params, "preparing "+r.game+" failed: "+detail)
}

// fileSays reports whether the file at path holds words.
func fileSays(path, words string) bool {
	data, err := os.ReadFile(path)
	return err == nil && strings.Contains(string(data), words)
}

func notEmpty(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Size() > 0
}

// bananaLastLines returns the last n lines of the log at path that are not progress, as one text; "" for none.
// Progress is what the launcher leaves out of its own message: lines starting with "progress".
func bananaLastLines(path string, n int) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var kept []string
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimRight(line, "\r\n"); line != "" && !strings.HasPrefix(line, "progress") {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept[max(len(kept)-n, 0):], "\n")
}
