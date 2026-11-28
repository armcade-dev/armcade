package titles

import "testing"

func TestClean(t *testing.T) {
	tests := map[string]string{
		"/roms/switch/Mario Kart 8 Deluxe.nsp":                         "Mario Kart 8 Deluxe",
		"Mario Kart 8 Deluxe [0100152000022000][v0].nsp":               "Mario Kart 8 Deluxe",
		"Pokémon Colosseum (Europe) (En,Fr,De,Es,It).rvz":              "Pokémon Colosseum",
		"Final Fantasy X (USA) (Disc 1) (Rev 1).chd":                   "Final Fantasy X",
		"Super_Mario_Odyssey_[v1.3.0].xci":                             "Super Mario Odyssey",
		"The Legend of Zelda - Breath of the Wild (Europe) - .nsp":     "The Legend of Zelda: Breath of the Wild",
		"Luigi's Mansion (USA).iso":                                    "Luigi's Mansion",
		"[0100000000010000].nsp":                                       "[0100000000010000]",
		"F-Zero GX":                                                    "F-Zero GX",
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
