package catalog

func init() {
	type params = map[string]float64
	wet := func(kind string, mix float64) ChainStep { return ChainStep{Type: kind, Mix: mix} }
	insert := func(kind string, p params) ChainStep { return ChainStep{Type: kind, Mix: 1, Params: p} }
	eq := func(hp, lp, air float64) ChainStep {
		return insert("eq", params{"lowcut": hp, "highcut": lp, "highGain": air, "output": -3})
	}
	comp := func(ratio, attack float64) ChainStep {
		return insert("compressor", params{"threshold": -20, "ratio": ratio, "attack": attack})
	}
	tune := func(speed float64) ChainStep { return insert("autotune", params{"speed": speed}) }
	drive := func(db float64) ChainStep { return insert("saturation", params{"drive": db, "output": -db * .7}) }
	add := func(id, label string, steps ...ChainStep) {
		AddChain(&Chain{Name: id, Label: label, Use: "vocal", Steps: steps})
	}
	ess := wet("deesser", 1)
	add("pop", "Pop", eq(85, 20000, 2), tune(36), comp(3, 10), ess, wet("plate", .12))
	add("rap", "Rap", eq(80, 18000, 1), comp(5, 4), ess, drive(3), wet("room", .055))
	add("trap", "Trap", eq(100, 19000, 2), tune(2), comp(4, 5), ess, wet("duckdelay", .15))
	add("indie", "Indie", eq(90, 12000, -1), drive(5), comp(2, 22), wet("spring", .13))
	add("ballad", "Ballad", eq(75, 21000, 1), comp(2, 25), ess, wet("hall", .17))
	add("radio", "Radio", eq(95, 16000, 1), comp(6, 3), ess, drive(2))
	add("whisper", "Whisper", eq(140, 18000, 3), ess, comp(4, 12), wet("shimmer", .09))
	add("robot", "Robot", eq(120, 14000, 0), tune(0), wet("ringmod", .38), wet("flanger", .14))
	add("choir", "Choir", eq(100, 18000, 0), wet("harmoniser", .3), wet("ensemble", .12), wet("hall", .15))
	add("telephone", "Telephone", eq(350, 3200, 0), comp(5, 6), drive(8))
	add("podcast", "Podcast", wet("deplosive", 1), eq(75, 17000, 0), ess, comp(3, 14))
	add("metal", "Metal", eq(115, 13000, 1), comp(6, 6), drive(9), wet("room", .08))
	add("lo-fi", "Lo-fi", eq(220, 5200, -3), drive(6), wet("vibrato", .18), wet("dubdelay", .1))
	add("hyperpop", "Hyperpop", eq(125, 20000, 3), tune(0), comp(5, 4), ess, wet("dimension", .2), wet("plate", .1))
}
