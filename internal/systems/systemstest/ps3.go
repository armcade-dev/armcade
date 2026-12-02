package systemstest

// PS3Files returns a PS3 game disc's files that recognition reads (path → content), as in a JB folder or an ISO.
func PS3Files(titleID, title string) map[string]string {
	return map[string]string{
		"PS3_DISC.SFB":       ".SFB\x00\x01\x00\x00",
		"PS3_GAME/PARAM.SFO": string(ParamSFO(map[string]string{"TITLE_ID": titleID, "TITLE": title, "CATEGORY": "DG"})),
	}
}

// PS3Disc returns a PS3 game ISO with titleID and title in its PARAM.SFO; its volume names no system, as a PS3's.
func PS3Disc(titleID, title string) []byte { return ISO("", PS3Files(titleID, title)) }
