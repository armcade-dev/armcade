package retroachievements

import (
	"reflect"
	"testing"
)

// ach builds an achievement: mode "sc" earned in softcore only, "hc" earned in hardcore (and so in both), "" locked.
func ach(id int, typ, mode string) Achievement {
	return Achievement{ID: id, Type: typ, Unlocked: mode == "sc" || mode == "hc", UnlockedHardcore: mode == "hc"}
}

func TestStoryOf(t *testing.T) {
	tests := []struct {
		name string
		in   []Achievement
		want *Story
	}{
		{"untyped", []Achievement{ach(1, "", "hc"), ach(2, "", "")}, nil},
		{"empty", nil, nil},
		{"missable only", []Achievement{ach(1, "missable", "")}, nil},
		{
			"progression only, partial",
			[]Achievement{ach(1, "progression", "hc"), ach(2, "progression", ""), ach(3, "progression", "")},
			&Story{Total: 3, Unlocked: 1, UnlockedHC: 1, Next: 2, NextHC: 2},
		},
		{
			"progression only, beaten",
			[]Achievement{ach(1, "progression", "hc"), ach(2, "progression", "hc"), ach(3, "", "")},
			&Story{Total: 2, Unlocked: 2, UnlockedHC: 2, Beaten: true, BeatenHC: true},
		},
		{
			"progression done, win condition pending",
			[]Achievement{ach(1, "progression", "hc"), ach(2, "win_condition", ""), ach(3, "win_condition", "")},
			&Story{Total: 2, WinCondition: true, Unlocked: 1, UnlockedHC: 1, Next: 2, NextHC: 2},
		},
		{
			"any one win condition wins",
			[]Achievement{ach(1, "progression", "hc"), ach(2, "win_condition", ""), ach(3, "win_condition", "hc")},
			&Story{Total: 2, WinCondition: true, Unlocked: 2, UnlockedHC: 2, Beaten: true, BeatenHC: true},
		},
		{
			"win earned but progression left",
			[]Achievement{ach(1, "progression", ""), ach(2, "win_condition", "hc")},
			&Story{Total: 2, WinCondition: true, Unlocked: 1, UnlockedHC: 1, Next: 1, NextHC: 1},
		},
		{
			"win conditions only, unearned",
			[]Achievement{ach(5, "win_condition", ""), ach(6, "win_condition", "")},
			&Story{Total: 1, WinCondition: true, Next: 5, NextHC: 5},
		},
		{
			"win conditions only, one earned",
			[]Achievement{ach(5, "win_condition", ""), ach(6, "win_condition", "hc")},
			&Story{Total: 1, WinCondition: true, Unlocked: 1, UnlockedHC: 1, Beaten: true, BeatenHC: true},
		},
		{
			"next follows array order, not id",
			[]Achievement{ach(9, "progression", "hc"), ach(4, "progression", ""), ach(2, "progression", "")},
			&Story{Total: 3, Unlocked: 1, UnlockedHC: 1, Next: 4, NextHC: 4},
		},
		{
			"softcore and hardcore differ",
			[]Achievement{
				ach(1, "progression", "hc"), ach(2, "progression", "sc"),
				ach(3, "win_condition", "sc"),
			},
			&Story{Total: 3, WinCondition: true, Unlocked: 3, UnlockedHC: 1, Beaten: true, Next: 0, NextHC: 2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := StoryOf(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("StoryOf = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestMissableLocked(t *testing.T) {
	in := []Achievement{
		ach(1, "missable", ""), ach(2, "missable", "sc"), ach(3, "missable", "hc"),
		ach(4, "progression", ""), ach(5, "", ""),
	}
	sc, hc := MissableLocked(in)
	if sc != 1 || hc != 2 {
		t.Errorf("MissableLocked = %d, %d; want 1, 2", sc, hc)
	}
	if sc, hc := MissableLocked(nil); sc != 0 || hc != 0 {
		t.Errorf("MissableLocked(nil) = %d, %d; want 0, 0", sc, hc)
	}
}
