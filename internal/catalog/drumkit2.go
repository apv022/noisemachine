package catalog

func init() {
	params := drumParams()
	var parts []string
	for _, d := range DrumPieces {
		parts = append(parts, d.Name)
	}
	params = append(params, lin("snap", "Stick attack", "", 0, 1, .15), lin("sub", "Kick sub layer", "", 0, 1, .25), lin("scatter", "Pitch variation", "semi", 0, 1, 0))
	AddInstrument(&Kind{Type: "drumkit2", Label: "Studio drum kit", Desc: "Fourteen synthesized drums with sub and attack layers, pitch variation and individual bus outputs", Params: params, Parts: parts})
	for _, k := range []struct {
		id, label                                    string
		tune, decay, tone, snap, sub, scatter, drive float64
	}{
		{"808", "Round 808", -2, 1.85, .43, .09, .62, 0, .15},
		{"909", "Punch 909", 1, 1.05, .73, .5, .18, 0, .23},
		{"cr78", "Compact rhythm", 4, .62, .46, .35, .04, 0, .05},
		{"room", "Room kit", 0, 1.4, .57, .4, .08, .48, .08},
		{"trap", "Trap", -4, 2.3, .8, .31, .77, .09, .24},
		{"lofi", "Dust", -2, .82, .18, .18, .34, .64, .36},
		{"industrial", "Found metal", 5, 1.3, .9, .8, .42, .83, .69},
	} {
		p := map[string]float64{"level": map[string]float64{"808": .265, "909": .282, "cr78": .358, "industrial": .251, "lofi": .318, "room": .266, "trap": .200}[k.id], "snap": k.snap, "sub": k.sub, "scatter": k.scatter, "drive": k.drive}
		for _, d := range DrumPieces {
			p[d.Name+".tone"] = k.tone
			p[d.Name+".tune"] = k.tune
			p[d.Name+".decay"] = k.decay
		}
		addPreset(&Preset{Name: "drumkit2/" + k.id, Kind: "drumkit2", Label: k.label, Params: p})
	}
}
