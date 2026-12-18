package retroachievements

// achievementType is an Achievement's Type that the story reads; the field keeps RA's value as it comes.
type achievementType string

const (
	achievementTypeProgression  achievementType = "progression"
	achievementTypeWinCondition achievementType = "win_condition"
	achievementTypeMissable     achievementType = "missable"
)

// Story is how far a game's set is from beaten, by RetroAchievements' own definition: every progression
// achievement, plus any one win condition when the set has them.
type Story struct {
	Total        int  `json:"total"`
	WinCondition bool `json:"win_condition"`
	Unlocked     int  `json:"unlocked"`
	UnlockedHC   int  `json:"unlocked_hardcore"`
	Beaten       bool `json:"beaten"`
	BeatenHC     bool `json:"beaten_hardcore"`
	Next         int  `json:"next,omitempty"`
	NextHC       int  `json:"next_hardcore,omitempty"`
}

// StoryOf derives the story from a set in display order, or nil when the set has no progression or win condition.
func StoryOf(achievements []Achievement) *Story {
	var progression, winConditions []Achievement
	for _, a := range achievements {
		switch achievementType(a.Type) {
		case achievementTypeProgression:
			progression = append(progression, a)
		case achievementTypeWinCondition:
			winConditions = append(winConditions, a)
		default: // missable and untyped ones are not on the beaten path
		}
	}
	if len(progression) == 0 && len(winConditions) == 0 {
		return nil
	}
	s := &Story{Total: len(progression), WinCondition: len(winConditions) > 0}
	if s.WinCondition {
		s.Total++
	}
	s.Unlocked, s.Beaten, s.Next = storyMode(progression, winConditions, earnedSoftcore)
	s.UnlockedHC, s.BeatenHC, s.NextHC = storyMode(progression, winConditions, earnedHardcore)
	return s
}

// MissableLocked counts the missable achievements not yet earned, in softcore and in hardcore.
func MissableLocked(achievements []Achievement) (softcore, hardcore int) {
	for _, a := range achievements {
		if achievementType(a.Type) != achievementTypeMissable {
			continue
		}
		if !earnedSoftcore(a) {
			softcore++
		}
		if !earnedHardcore(a) {
			hardcore++
		}
	}
	return softcore, hardcore
}

func earnedSoftcore(a Achievement) bool { return a.Unlocked || a.UnlockedHardcore }
func earnedHardcore(a Achievement) bool { return a.UnlockedHardcore }

// storyMode is the story for one mode: achievements earned on the beaten path, whether it is beaten, and the ID of
// the next one to earn (0 when none).
func storyMode(progression, winConditions []Achievement, earned func(Achievement) bool) (unlocked int, beaten bool, next int) {
	for _, a := range progression {
		if earned(a) {
			unlocked++
		} else if next == 0 {
			next = a.ID
		}
	}
	allProgression := unlocked == len(progression)
	winEarned := false
	for _, a := range winConditions {
		if earned(a) {
			winEarned = true
		}
	}
	if winEarned {
		unlocked++
	}
	if next == 0 && !winEarned && len(winConditions) > 0 {
		next = winConditions[0].ID
	}
	beaten = allProgression && (len(winConditions) == 0 || winEarned)
	return unlocked, beaten, next
}
