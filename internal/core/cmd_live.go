package core

import "context"

// LiveHub owns the server's device. Local, one-shot CLI processes have none.
type LiveHub interface {
	LiveCommand(context.Context, string, Args) (any, error)
}

func init() {
	ui := map[string][]string{
		"launcher.play":    {"launch:play"},
		"live.control":     {"commands:live-control", "mixer:preview"},
		"live.note":        {"midi:live-note"},
		"audio.status":     {"mixer:output"},
		"audio.devices":    {"mixer:inputs"},
		"transport.record": {"mixer:record"},
		"audio.set":        {"mixer:live-on"}, "audio.close": {"mixer:live-off"},
		"transport.play": {"transport:live-play"}, "transport.stop": {"transport:live-stop"},
		"transport.seek": {"transport:live-seek"},
	}
	add := func(name, summary, example string, params ...Param) {
		Register(&Command{Name: name, UI: ui[name], Summary: summary, Example: "noisemachine " + example, Params: params, Run: func(c *Ctx) (any, error) {
			if c.E.Live == nil {
				return nil, Errf("unavailable", "start noisemachine serve for this project first")
			}
			result, err := c.E.Live.LiveCommand(c.Context, name, c.Args)
			if err != nil && name == "audio.devices" && c.Args.Bool("optional") && c.Context.Err() == nil {
				c.Warn("Native device discovery unavailable: %v", err)
				return []any{}, nil
			}
			return result, err
		}})
	}
	backend := pEnum("backend", "Linux audio backend", "pulse", "alsa", "jack", "null")
	add("audio.devices", "List native playback or recording devices", "audio devices --backend pulse", def(backend, "pulse"), pBool("capture", "List inputs"), pBool("optional", "Return an empty list and a warning if the sound system is unavailable"))
	add("audio.set", "Open the live device for this session", "audio set --backend pulse --period 256", backend, pStr("output", "Playback device ID from audio devices"), pStr("input", "Capture device ID, omit to disable capture"), def(pInt("period", "Frames per device period", 64, 2048), 256.0), pInt("rate", "Device sample rate in Hz", 8000, 192000))
	add("audio.test", "Play a test click and measure its return through a loopback input", "audio test")
	add("audio.close", "Release the native device", "audio close")
	add("audio.status", "Read device, dropouts, playhead and meters", "audio status")
	add("launcher.play", "Loop a launcher row on the native device or return to the arrangement", "launcher play --row row1", pID("row", "Row ID"), pBool("back", "Resume the arrangement"), def(pNum("grid", "Launch grid in beats, 0 immediate, -1 next bar", -1, 64), -1.))
	add("transport.play", "Play through the native output from a beat or the current position", "transport play --beat 0", pBeats("beat", "Start position"), pBool("click", "Enable click during playback"))
	add("transport.stop", "Stop native playback at the current beat", "transport stop")
	add("transport.seek", "Move the native playhead", "transport seek --beat 4", req(pBeats("beat", "Destination")))
	add("transport.record", "Record armed audio tracks to a recoverable session until transport stop", "transport record --beat 0 --countIn 1", pBeats("beat", "Record from this beat"), pInt("countIn", "Bars of clicks before recording", 0, 8), pBool("click", "Click while recording"))
	track := req(pID("track", "Track ID"))
	add("live.note", "Play a note on an instrument track, velocity zero releases it", "live note --track t1 --pitch C4 --velocity 0.7", track, req(pPitch("pitch", "Note")), req(pNum("velocity", "Note velocity, zero for note off", 0, 1)))
	add("live.control", "Preview a mixer move until released", "live control --track t1 --target gain --value -6", track, req(pStr("target", "gain, pan, inst/<name> or fx/<id>/<name>")), pNum("value", "Within catalog limits", -1000000, 1000000), pBool("release", "Return to the stored setting"))
}
