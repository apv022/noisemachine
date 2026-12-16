// AudioWorklet that forwards mono input blocks to the main thread while
// recording. Runs on the audio rendering thread.
class NMRecorder extends AudioWorkletProcessor {
  constructor() {
    super();
    this.on = false;
    this.buf = new Float32Array(4096);
    this.n = 0;
    this.port.onmessage = e => {
      if (e.data.type === 'start') { this.on = true; this.n = 0; this.port.postMessage({ type: 'started', time: currentTime }); }
      if (e.data.type === 'stop') { this.flush(); this.on = false; }
    };
  }
  flush() {
    if (this.n > 0) {
      this.port.postMessage({ type: 'chunk', data: this.buf.slice(0, this.n) });
      this.n = 0;
    }
  }
  process(inputs) {
    const ch = inputs[0] && inputs[0][0];
    if (this.on && ch) {
      for (let i = 0; i < ch.length; i++) {
        this.buf[this.n++] = ch[i];
        if (this.n === this.buf.length) this.flush();
      }
    }
    return true;
  }
}
registerProcessor('nm-recorder', NMRecorder);
