package titles

import "testing"

func TestClean(t *testing.T) {
	tests := map[string]string{
		"/roms/switch/Mario Kart 8 Deluxe.nsp":                       "Mario Kart 8 Deluxe",
		"Mario Kart 8 Deluxe [0100152000022000][v0].nsp":             "Mario Kart 8 Deluxe",
		"Pokémon Colosseum (Europe) (En,Fr,De,Es,It).rvz":            "Pokémon Colosseum",
		"Final Fantasy X (USA) (Disc 1) (Rev 1).chd":                 "Final Fantasy X",
		"Super_Mario_Odyssey_[v1.3.0].xci":                           "Super Mario Odyssey",
		"The Legend of Zelda - Breath of the Wild (Europe) - .nsp":   "The Legend of Zelda: Breath of the Wild",
		"Luigi's Mansion (USA).iso":                                  "Luigi's Mansion",
		"[0100000000010000].nsp":                                     "[0100000000010000]",
		"0004000E00164800 Pokemon Sun (CTR-U-BNDA) (v2.4.0) (W).cia": "Pokemon Sun",
		"F-Zero GX": "F-Zero GX",
		"Tales of Symphonia (USA) (Disc 2) [!].iso":                    "Tales of Symphonia",
		"Metroid Prime Trilogy (Europe) (En,Fr,De,Es,It) (Rev 1).wbfs": "Metroid Prime Trilogy",
		// No-Intro's and Redump's trailing articles go back in front; their " - " is a colon
		"Legend of Zelda, The - The Wind Waker (Europe) (En,Fr,De,Es,It).rvz": "The Legend of Zelda: The Wind Waker",
		"Sims, Les (France).iso":                             "Les Sims",
		"Aventure, L' (France).iso":                          "L'Aventure",
		"Siedler, Die - Aufbruch der Kulturen (Germany).iso": "Die Siedler: Aufbruch der Kulturen",
		"Star Wars - Episode I - Racer (USA).iso":            "Star Wars: Episode I: Racer",
		"Mario Kart - Double Dash!! (Europe).rvz":            "Mario Kart: Double Dash!!",
		"Batman, Robin and Joker (USA).iso":                  "Batman, Robin and Joker",
		"SUPER MARIO ODYSSEY.nsp":                            "SUPER MARIO ODYSSEY",
	}
	for in, want := range tests {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDisc(t *testing.T) {
	tests := map[string]DiscTag{
		"/roms/gc/Killer7 (Europe) (En,Fr,De) (Disc 1).rvz":     {"Killer7 (Europe) (En,Fr,De)", 1, 0},
		"Final Fantasy X (USA) (Disc 2) (Rev 1).chd":            {"Final Fantasy X (USA) (Rev 1)", 2, 0},
		"Riven (Europe) (Disc 3 of 5).chd":                      {"Riven (Europe)", 3, 5},
		"Game (Japan) (Disk 2).cue":                             {"Game (Japan)", 2, 0},
		"Game (CD 1).iso":                                       {"Game", 1, 0},
		"Game (USA) (Disc B).chd":                               {"Game (USA)", 2, 0},
		"Gran Turismo 2 (Europe) (Disc 1) (Arcade Mode).chd":    {"Gran Turismo 2 (Europe) (Arcade Mode)", 1, 0},
		"Resident Evil 4 (Europe) (En,Fr,De,Es,It) (Disc 10).x": {"Resident Evil 4 (Europe) (En,Fr,De,Es,It)", 10, 0},
	}
	for in, want := range tests {
		if got, ok := Disc(in); !ok || got != want {
			t.Errorf("Disc(%q) = %+v, %v; want %+v", in, got, ok, want)
		}
	}
	for _, in := range []string{"Luigi's Mansion (USA).iso", "Game [Disc1of2].chd", "Game - CD1.chd", "Game Disc 1.chd",
		"Game (Disc 0).chd", "Game (Disc 1) (Disc 2).chd"} {
		if got, ok := Disc(in); ok {
			t.Errorf("Disc(%q) = %+v, want none", in, got)
		}
	}
}
