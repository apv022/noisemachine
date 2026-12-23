// audio.js: the browser's audio side. It never renders music itself; the Go
// renderer is the only DSP path. The browser plays server-rendered WAVs
// through Web Audio, records from getUserMedia, and plays count-in clicks.

import { fileURL, reportClient } from './api.js';

export class Audio {
  constructor() {
    this.ctx = null;
    this.src = null;
    this.startedAt = 0;     // ctx time when playback started
    this.startSec = 0;      // song seconds at that moment
    this.durationSec = 0;
    this.meters = null;
    this.playing = false;
    this.onEnded = () => {};
    this.analyser = null;
  }

  get unlocked() { return !!this.ctx && this.ctx.state === 'running'; }

  // unlock must run inside a user gesture (browsers block sound until then).
  async unlock() {
    if (!this.ctx) {
      const AC = window.AudioContext || window.webkitAudioContext;
      if (!AC) throw new Error('This browser has no Web Audio support');
      this.ctx = new AC();
      this.analyser = this.ctx.createAnalyser();
      this.analyser.fftSize = 2048;
      this.analyser.connect(this.ctx.destination);
    }
    if (this.ctx.state !== 'running') await this.ctx.resume();
    this.report();
    return this.unlocked;
  }

  report() {
    reportClient({
      audioUnlocked: this.unlocked,
      sampleRate: this.ctx ? this.ctx.sampleRate : 0,
      outputLatencyMs: this.ctx ? 1000 * ((this.ctx.outputLatency || 0) + (this.ctx.baseLatency || 0)) : 0,
      playing: this.playing,
      positionSec: this.position(),
    });
  }

  async fetchBuffer(rel) {
    const r = await fetch(fileURL(rel) + '&t=' + Date.now());
    if (!r.ok) throw new Error('could not load ' + rel);
    const ab = await r.arrayBuffer();
    return this.ctx.decodeAudioData(ab);
  }

  // play a rendered file (msg from the server: {file, startSec, meters}).
  async playFile(msg, when = 0) {
    if (!this.unlocked) throw new Error('Audio is locked: click anywhere once to allow sound');
    this.stop(true);
    const buf = await this.fetchBuffer(msg.file);
    if (msg.meters) {
      fetch(fileURL(msg.meters)).then(r => r.ok ? r.json() : null).then(m => { this.meters = m; }).catch(() => { this.meters = null; });
    } else this.meters = null;
    const src = this.ctx.createBufferSource();
    src.buffer = buf;
    src.connect(this.analyser);
    const t0 = this.ctx.currentTime + Math.max(0.03, when);
    src.start(t0);
    this.src = src;
    this.startedAt = t0;
    this.startSec = msg.startSec || 0;
    this.durationSec = buf.duration;
    this.playing = true;
    src.onended = () => {
      if (this.src === src) { this.playing = false; this.src = null; this.report(); this.onEnded(); }
    };
    this.report();
    return t0;
  }

  stop(quiet) {
    if (this.src) {
      try { this.src.stop(); } catch (_) { /* already stopped */ }
      this.src.onended = null;
      this.src = null;
    }
    const was = this.playing;
    this.playing = false;
    if (!quiet && was) this.report();
  }

  // song position in seconds (transport clock = AudioContext clock).
  position() {
    if (!this.playing || !this.ctx) return null;
    return this.startSec + Math.max(0, this.ctx.currentTime - this.startedAt);
  }

  // peak level of the master output right now (linear 0..1+).
  masterPeak() {
    if (!this.analyser) return 0;
    if (this.peakBuffer?.length !== this.analyser.fftSize) this.peakBuffer = new Float32Array(this.analyser.fftSize);
    const a = this.peakBuffer;
    this.analyser.getFloatTimeDomainData(a);
    let p = 0;
    for (let i = 0; i < a.length; i++) { const v = Math.abs(a[i]); if (v > p) p = v; }
    return p;
  }

  // per-track meter value at the current position from the render's meter file.
  trackLevel(id) {
    const m = this.meters;
    if (!m || !m.meters || !m.meters[id] || !this.playing) return 0;
    const pos = (this.ctx.currentTime - this.startedAt);
    const i = Math.floor(pos * m.sampleRate / m.meterBlock);
    const arr = m.meters[id];
    return i >= 0 && i < arr.length ? arr[i] : 0;
  }

  // schedule count-in clicks; returns the ctx time the downbeat lands on.
  countIn(beats, bpm, beatsPerBar, level = 0.5) {
    const spb = 60 / bpm;
    const t0 = this.ctx.currentTime + 0.1;
    for (let i = 0; i < beats; i++) {
      const t = t0 + i * spb;
      const o = this.ctx.createOscillator();
      const g = this.ctx.createGain();
      o.frequency.value = (i % beatsPerBar === 0) ? 1760 : 1320;
      g.gain.setValueAtTime(0, t);
      g.gain.linearRampToValueAtTime(level, t + 0.002);
      g.gain.exponentialRampToValueAtTime(0.0001, t + 0.06);
      o.connect(g).connect(this.ctx.destination);
      o.start(t); o.stop(t + 0.08);
    }
    return t0 + beats * spb;
  }

  latencyMs() {
    if (!this.ctx) return 0;
    return 1000 * ((this.ctx.outputLatency || 0) + (this.ctx.baseLatency || 0));
  }
}

// Recorder captures a mic stream into Float32 chunks on an AudioWorklet
// (off the UI thread) and encodes WAV in a worker.
export class Recorder {
  constructor(audio) {
    this.audio = audio;
    this.stream = null;
    this.node = null;
    this.chunks = [];
    this.channels = 1;
    this.recording = false;
    this.monitorGain = null;
    this.analyser = null;
    this.startCtxTime = 0;
  }

  static async devices() {
    if (!navigator.mediaDevices || !navigator.mediaDevices.enumerateDevices) return [];
    const list = await navigator.mediaDevices.enumerateDevices();
    return list.filter(d => d.kind === 'audioinput');
  }

  // open asks for permission and starts metering (not recording).
  async open(deviceId) {
    this.close();
    if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
      throw new Error('This browser cannot capture audio here (needs a secure context such as http://127.0.0.1)');
    }
    const constraints = { audio: { echoCancellation: false, noiseSuppression: false, autoGainControl: false, channelCount: 1 } };
    if (deviceId) constraints.audio.deviceId = { exact: deviceId };
    this.stream = await navigator.mediaDevices.getUserMedia(constraints);
    const ctx = this.audio.ctx;
    await ctx.audioWorklet.addModule('/static/rec-worklet.js');
    const source = ctx.createMediaStreamSource(this.stream);
    this.node = new AudioWorkletNode(ctx, 'nm-recorder', { numberOfInputs: 1, numberOfOutputs: 1, channelCount: 1, channelCountMode: 'explicit' });
    this.node.port.onmessage = e => {
      if (e.data.type === 'chunk' && this.recording) this.chunks.push(e.data.data);
      if (e.data.type === 'started') this.startCtxTime = e.data.time;
    };
    this.analyser = ctx.createAnalyser();
    this.analyser.fftSize = 1024;
    this.monitorGain = ctx.createGain();
    this.monitorGain.gain.value = 0; // monitoring off by default
    source.connect(this.node);
    source.connect(this.analyser);
    source.connect(this.monitorGain).connect(ctx.destination);
    // the worklet must be pulled by the graph to run
    const sink = ctx.createGain(); sink.gain.value = 0;
    this.node.connect(sink).connect(ctx.destination);
    const track = this.stream.getAudioTracks()[0];
    return { label: track ? track.label : 'input', settings: track && track.getSettings ? track.getSettings() : {} };
  }

  setMonitor(on) { if (this.monitorGain) this.monitorGain.gain.value = on ? 1 : 0; }

  level() {
    if (!this.analyser) return 0;
    if (this.peakBuffer?.length !== this.analyser.fftSize) this.peakBuffer = new Float32Array(this.analyser.fftSize);
    const a = this.peakBuffer;
    this.analyser.getFloatTimeDomainData(a);
    let p = 0;
    for (let i = 0; i < a.length; i++) { const v = Math.abs(a[i]); if (v > p) p = v; }
    return p;
  }

  start() {
    this.chunks = [];
    this.recording = true;
    this.node.port.postMessage({ type: 'start' });
  }

  async stop() {
    this.recording = false;
    this.node.port.postMessage({ type: 'stop' });
    await new Promise(r => setTimeout(r, 60));
    const chunks = this.chunks;
    this.chunks = [];
    return encodeWAV(chunks, this.audio.ctx.sampleRate);
  }

  cancel() { this.recording = false; this.chunks = []; if (this.node) this.node.port.postMessage({ type: 'stop' }); }

  close() {
    this.cancel();
    if (this.stream) this.stream.getTracks().forEach(t => t.stop());
    this.stream = null;
    if (this.node) { try { this.node.disconnect(); } catch (_) { /* ok */ } }
    this.node = null;
  }
}

function encodeWAV(chunks, rate) {
  return new Promise((resolve, reject) => {
    const w = new Worker('/static/wav-worker.js');
    w.onmessage = e => { w.terminate(); resolve(new Blob([e.data.wav], { type: 'audio/wav' })); };
    w.onerror = e => { w.terminate(); reject(new Error(e.message || 'WAV encoding failed')); };
    w.postMessage({ chunks, rate }, chunks.map(c => c.buffer));
  });
}
