package catalog

import "strconv"

// Original patches. Each pair is a carrier and a modulator in algorithm 5.
// Use all six operators for distinct attacks and sustained harmonics.
func init() {
	for _, v := range []struct {
		id, label              string
		ratios                 [6]int
		levels                 [6]int
		tail, attack, feedback int
	}{
		{"morning", "Morning tines", [6]int{1, 1, 2, 3, 4, 7}, [6]int{96, 73, 88, 69, 81, 74}, 60, 95, 2},
		{"dust", "Dust piano", [6]int{1, 3, 1, 2, 2, 5}, [6]int{96, 74, 85, 61, 81, 71}, 72, 99, 1},
		{"ice", "Ice bell", [6]int{1, 5, 3, 7, 6, 11}, [6]int{95, 81, 88, 73, 82, 78}, 39, 99, 2},
		{"wood", "Wood mallet", [6]int{1, 2, 3, 4, 4, 6}, [6]int{96, 69, 87, 64, 82, 74}, 85, 99, 1},
		{"vessel", "Bronze vessel", [6]int{1, 4, 2, 7, 5, 9}, [6]int{96, 84, 85, 80, 82, 77}, 43, 97, 4},
		{"wire", "Wire pluck", [6]int{1, 2, 2, 1, 3, 6}, [6]int{96, 83, 89, 81, 82, 75}, 76, 99, 3},
		{"round", "Round bass", [6]int{1, 1, 2, 2, 3, 3}, [6]int{96, 72, 87, 61, 79, 62}, 85, 99, 0},
		{"reed", "River reed", [6]int{1, 2, 3, 2, 5, 4}, [6]int{95, 76, 87, 73, 83, 70}, 66, 66, 1},
		{"horn", "Muted horn", [6]int{1, 1, 2, 1, 3, 2}, [6]int{95, 85, 88, 75, 82, 72}, 63, 68, 3},
		{"glow", "Glass glow", [6]int{1, 3, 2, 5, 4, 9}, [6]int{96, 65, 87, 71, 84, 69}, 46, 51, 1},
		{"drift", "Drift pad", [6]int{1, 1, 1, 3, 2, 4}, [6]int{96, 70, 88, 75, 80, 76}, 39, 48, 2},
		{"haze", "Amber haze", [6]int{1, 2, 2, 5, 3, 8}, [6]int{96, 72, 86, 76, 84, 69}, 41, 54, 4},
	} {
		params := map[string]float64{"algorithm": 5, "feedback": float64(v.feedback), "op3.detune": -3, "op5.detune": 3}
		for i := range 6 {
			k := "op" + strconv.Itoa(i+1) + "."
			params[k+"coarse"] = float64(v.ratios[i])
			params[k+"level"] = float64(v.levels[i])
			params[k+"rate1"] = float64(v.attack)
			params[k+"rate4"] = float64(v.tail)
			if i%2 == 1 {
				params[k+"level2"] = 78
				params[k+"level3"] = 55
			}
		}
		addPreset(&Preset{Name: "fm6/" + v.id, Kind: "fm6", Label: v.label, Params: params})
	}
}
