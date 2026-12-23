# Third-party code

The licence files below are kept alongside the vendored sources.

| Library | Version | Licence | Use |
|---|---|---|---|
| [ui-kit](https://github.com/apv022/ui-kit) | 268b87a | [MIT](web/vendor/ui-kit/LICENSE) | Embedded styles, range control and icons |
| [LAME](https://lame.sourceforge.io/) | 3.100 | [LGPL](internal/codec/lame/COPYING), [distribution notes](internal/codec/lame/LICENSE) | MP3 encoding |
| [dr_mp3](https://github.com/mackron/dr_libs) | 0.7.4 | [Public domain or MIT-0](internal/codec/mp3dec/LICENSE) | MP3 decoding |
| [Opus](https://opus-codec.org/) | 1.4 | [BSD](internal/codec/opus/COPYING) | Opus encoding and decoding |
| [Vorbis](https://xiph.org/vorbis/) | 1.3.7 | [BSD](internal/codec/vorbis/COPYING) | Vorbis encoding and decoding |
| [libogg](https://xiph.org/ogg/) | Bundled subset, version unspecified | [BSD](internal/codec/vorbis/COPYING.ogg) | Vorbis bit packing and headers |
| [miniaudio](https://miniaud.io/) | 0.11.26 | [Public domain or MIT-0](internal/native/miniaudio/LICENSE) | Linux sound device I/O, with a local patch to request the full PulseAudio playback buffer and use its negotiated minimum write size |
| [Gorilla WebSocket](https://github.com/gorilla/websocket) | 1.5.3 | [BSD-2-Clause](vendor/github.com/gorilla/websocket/LICENSE) | Local live meters and performance controls |
| [RNNoise](https://github.com/xiph/rnnoise) | 0.1.1 (6cbfd53) | [BSD-3-Clause](internal/rnnoise/src/COPYING) | Voice denoising, including bundled weights |
