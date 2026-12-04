package retroachievements

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/armcade-dev/armcade/internal/errs"
)

// server answers dorequest.php as RetroAchievements does for user "ana" (in any case) with password "pw" or token
// "tok".
func server(t *testing.T) Client {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/dorequest.php" || r.FormValue("r") != "login2" || r.Header.Get("User-Agent") != "Armcade/test" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if !strings.EqualFold(r.FormValue("u"), "ana") || (r.FormValue("p") != "pw" && r.FormValue("t") != "tok") {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"Success":false,"Error":"Invalid User/Password combination.","Code":"invalid_credentials"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Success":true,"User":"Ana","Token":"tok","Score":120,"SoftcoreScore":7,"Messages":0}`))
	}))
	t.Cleanup(s.Close)
	return Client{URL: s.URL, HTTP: s.Client(), UserAgent: "Armcade/test"}
}

func TestLoginReturnsTheAccountsToken(t *testing.T) {
	c := server(t)
	a, p, err := c.Login(context.Background(), "ana", "pw")
	if err != nil || a != (Account{User: "Ana", Token: "tok"}) || p != (Profile{User: "Ana", Score: 120, SoftcoreScore: 7}) {
		t.Fatalf("got %+v %+v %v", a, p, err)
	}
	if p, err := c.Check(context.Background(), a); err != nil || p.Score != 120 {
		t.Errorf("check: %+v %v", p, err)
	}
}

func TestRefusedAndUnreachable(t *testing.T) {
	c := server(t)
	if _, _, err := c.Login(context.Background(), "ana", "wrong"); errs.CodeOf(err) != errs.CodeAuthFailed {
		t.Errorf("wrong password: %v", err)
	}
	if _, err := c.Check(context.Background(), Account{User: "ana", Token: "old"}); errs.CodeOf(err) != errs.CodeAuthFailed {
		t.Errorf("revoked token: %v", err)
	}
	c.URL += "/nothing-here"
	if _, _, err := c.Login(context.Background(), "ana", "pw"); errs.CodeOf(err) != errs.CodeDownloadFailed {
		t.Errorf("not the API: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := c.Login(ctx, "ana", "pw"); errs.CodeOf(err) != errs.CodeCancelled {
		t.Errorf("cancelled: %v", err)
	}
}

func TestTheAccountIsKeptForTheUserOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "armcade", "secrets.json")
	if _, ok, err := Load(path); ok || err != nil {
		t.Fatalf("nothing saved: %v %v", ok, err)
	}
	if err := Save(path, Account{User: "Ana", Token: "tok"}); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", info.Mode().Perm())
	}
	if a, ok, err := Load(path); !ok || err != nil || a.Token != "tok" {
		t.Errorf("load: %+v %v %v", a, ok, err)
	}
	if err := Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := Load(path); ok {
		t.Error("still there after Remove")
	}
	if err := Remove(path); err != nil {
		t.Errorf("removing twice: %v", err)
	}
}
