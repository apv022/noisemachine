// Noise Machine: waveform ribbons behind the hero, and a small Web Audio step
// sequencer so visitors can hear the idea. The app itself never runs in a page.

const reduce = matchMedia("(prefers-reduced-motion: reduce)").matches;
let energy = 0; // bumped by the toy's kick drum, decays every frame

/* ---------- hero ribbons ---------- */
function ribbons(cv: HTMLCanvasElement) {
  const ctx = cv.getContext("2d")!;
  let w = 0, h = 0, dpr = 1, mx = 0.5, my = 0.5, run = true;
  const size = () => {
    dpr = Math.min(2, devicePixelRatio || 1);
    w = cv.clientWidth; h = cv.clientHeight;
    cv.width = w * dpr; cv.height = h * dpr;
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  };
  size();
  addEventListener("resize", size);
  addEventListener("pointermove", (e) => { mx = e.clientX / innerWidth; my = e.clientY / innerHeight; });
  new IntersectionObserver((es) => (run = es[0].isIntersecting)).observe(cv);
  const cols = ["#e0a9ee", "#c58cf0", "#ff8fd0", "#9fb3ff", "#f3c46f", "#e0a9ee"];
  const bars = Array.from({ length: 64 }, () => Math.random());
  const draw = (t: number) => {
    requestAnimationFrame(draw);
    if (!run) return;
    const s = t / 1000;
    energy *= 0.94;
    ctx.clearRect(0, 0, w, h);
    ctx.globalCompositeOperation = "lighter";
    const cy = h * 0.42;
    for (let r = 0; r < cols.length; r++) {
      const amp = (h * 0.09 + r * 6) * (1 + energy * 1.6) * (0.7 + my * 0.6);
      const f = 0.0035 + r * 0.0009 + mx * 0.002, sp = 0.35 + r * 0.17, ph = r * 1.7;
      ctx.beginPath();
      for (let x = 0; x <= w; x += 6) {
        const env = Math.sin((x / w) * Math.PI) ** 1.4;
        const y = cy + env * amp * (Math.sin(x * f + s * sp + ph) + 0.35 * Math.sin(x * f * 2.7 - s * sp * 1.6 + ph) + 0.12 * Math.sin(x * 0.05 + s * 4));
        x ? ctx.lineTo(x, y) : ctx.moveTo(x, y);
      }
      ctx.strokeStyle = cols[r];
      ctx.globalAlpha = 0.16 + energy * 0.25;
      ctx.lineWidth = 1.4 + (r % 2);
      ctx.shadowColor = cols[r];
      ctx.shadowBlur = 18;
      ctx.stroke();
    }
    // spectrum along the bottom
    ctx.shadowBlur = 0;
    const bw = w / bars.length;
    for (let i = 0; i < bars.length; i++) {
      bars[i] += (Math.random() - 0.5) * 0.08 + (energy > 0.5 && i < 12 ? 0.08 : 0);
      bars[i] = Math.max(0.05, Math.min(1, bars[i] * 0.985 + 0.004));
      const bh = bars[i] * h * 0.16 * (1 - i / bars.length * 0.5);
      ctx.globalAlpha = 0.07 + bars[i] * 0.08;
      ctx.fillStyle = i % 3 ? "#e0a9ee" : "#f3c46f";
      ctx.fillRect(i * bw + 1, h * 0.92 - bh, bw - 2, bh);
    }
    ctx.globalAlpha = 1;
    ctx.globalCompositeOperation = "source-over";
  };
  if (reduce) { draw(4000); run = false; } else requestAnimationFrame(draw);
}

/* ---------- seeded randomness, like the app's pattern tools ---------- */
function rng(seed: number) {
  return () => { seed |= 0; seed = (seed + 0x6d2b79f5) | 0; let t = Math.imul(seed ^ (seed >>> 15), 1 | seed); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
}
function euclid(k: number, n: number, rot = 0) {
  const out: boolean[] = [];
  for (let i = 0; i < n; i++) out.push(((i + rot) * k) % n < k);
  return out;
}

/* ---------- step sequencer toy ---------- */
const ROWS = ["Kick", "Snare", "Hat", "Bass", "Lead"];
const SCALE = [0, 3, 5, 7, 10, 12, 15]; // D minor pentatonic, two octaves

function sequencer(root: HTMLElement) {
  const grid = root.querySelector<HTMLElement>("[data-seq-grid]")!;
  const play = root.querySelector<HTMLButtonElement>("[data-seq-play]")!;
  const scope = root.querySelector<HTMLCanvasElement>("[data-seq-scope]")!;
  const seedEl = root.querySelector<HTMLElement>("[data-seq-seed]")!;
  const knob = { bpm: 112, swing: 12, cut: 60, space: 35 };
  let seed = 1;
  let pat: boolean[][] = [];
  let notes: number[][] = [];

  const fresh = () => {
    pat = [
      euclid(5, 16, 0).map((v, i) => v || i === 0),
      Array.from({ length: 16 }, (_, i) => i % 8 === 4),
      Array.from({ length: 16 }, (_, i) => i % 2 === 0 || i === 7 || i === 15),
      euclid(7, 16, 2),
      Array.from({ length: 16 }, (_, i) => [0, 3, 6, 10, 11].includes(i)),
    ];
    const r = rng(seed);
    notes = [0, 1, 2].map(() => []).concat([Array.from({ length: 16 }, () => SCALE[Math.floor(r() * 4)]), Array.from({ length: 16 }, () => SCALE[Math.floor(r() * SCALE.length)])]);
  };
  const vary = () => {
    seed = (seed * 48271 + 11) % 2147483647 || 7;
    const r = rng(seed);
    pat[0] = euclid(3 + Math.floor(r() * 4), 16, Math.floor(r() * 3)).map((v, i) => v || i === 0);
    pat[1] = pat[1].map((v, i) => (i % 8 === 4) || (r() < 0.08 && i % 2 === 1));
    pat[2] = pat[2].map((_, i) => i % 2 === 0 ? r() < 0.92 : r() < 0.35);
    pat[3] = euclid(4 + Math.floor(r() * 5), 16, Math.floor(r() * 4));
    pat[4] = pat[4].map(() => r() < 0.3);
    notes[3] = notes[3].map(() => SCALE[Math.floor(r() * 4)]);
    notes[4] = notes[4].map(() => SCALE[Math.floor(r() * SCALE.length)]);
    seedEl.textContent = String(seed);
    render();
  };

  // grid
  const cells: HTMLButtonElement[][] = [];
  const build = () => {
    grid.innerHTML = "";
    ROWS.forEach((name, r) => {
      const row = document.createElement("div");
      row.className = "seq-row"; row.dataset.row = String(r);
      const lab = document.createElement("span"); lab.textContent = name; row.append(lab);
      cells[r] = [];
      for (let s = 0; s < 16; s++) {
        const b = document.createElement("button");
        b.type = "button"; b.className = "seq-cell";
        b.setAttribute("aria-label", `${name}, step ${s + 1}`);
        b.addEventListener("click", () => { pat[r][s] = !pat[r][s]; render(); if (!ac || ac.state !== "running") preview(r, s); });
        row.append(b); cells[r][s] = b;
      }
      grid.append(row);
    });
  };
  const render = () => cells.forEach((row, r) => row.forEach((b, s) => b.setAttribute("aria-pressed", String(pat[r][s]))));

  // audio
  let ac: AudioContext | null = null, out!: GainNode, an!: AnalyserNode, lp!: BiquadFilterNode, dly!: DelayNode, fb!: GainNode, wet!: GainNode, noise!: AudioBuffer;
  const setup = () => {
    if (ac) return;
    ac = new AudioContext();
    const comp = ac.createDynamicsCompressor(); comp.threshold.value = -14; comp.ratio.value = 4;
    out = ac.createGain(); out.gain.value = 0.7;
    an = ac.createAnalyser(); an.fftSize = 2048;
    out.connect(comp).connect(an).connect(ac.destination);
    lp = ac.createBiquadFilter(); lp.type = "lowpass"; lp.Q.value = 7; lp.connect(out);
    dly = ac.createDelay(1); fb = ac.createGain(); wet = ac.createGain();
    const tone = ac.createBiquadFilter(); tone.type = "lowpass"; tone.frequency.value = 2600;
    dly.connect(tone).connect(fb).connect(dly); tone.connect(wet).connect(out);
    noise = ac.createBuffer(1, ac.sampleRate, ac.sampleRate);
    const d = noise.getChannelData(0); for (let i = 0; i < d.length; i++) d[i] = Math.random() * 2 - 1;
    applyKnobs();
  };
  const applyKnobs = () => {
    if (!ac) return;
    const t = ac.currentTime;
    lp.frequency.setTargetAtTime(120 * Math.pow(2, knob.cut / 100 * 7.2), t, 0.03);
    dly.delayTime.setTargetAtTime((60 / knob.bpm) * 0.75, t, 0.05);
    fb.gain.setTargetAtTime(knob.space / 100 * 0.82, t, 0.05);
    wet.gain.setTargetAtTime(knob.space / 100, t, 0.05);
  };
  const env = (g: GainNode, t: number, a: number, peak: number, dec: number) => {
    g.gain.setValueAtTime(0.0001, t); g.gain.exponentialRampToValueAtTime(peak, t + a); g.gain.exponentialRampToValueAtTime(0.0001, t + a + dec);
  };
  const hz = (semi: number, base = 73.42) => base * Math.pow(2, semi / 12); // D2
  const voice = (r: number, s: number, t: number) => {
    const c = ac!;
    if (r === 0) {
      const o = c.createOscillator(), g = c.createGain();
      o.frequency.setValueAtTime(160, t); o.frequency.exponentialRampToValueAtTime(42, t + 0.14);
      env(g, t, 0.002, 1, 0.38); o.connect(g).connect(out); o.start(t); o.stop(t + 0.45);
      setTimeout(() => (energy = 1), Math.max(0, (t - c.currentTime) * 1000));
    } else if (r === 1 || r === 2) {
      const n = c.createBufferSource(); n.buffer = noise;
      const f = c.createBiquadFilter(); f.type = r === 1 ? "bandpass" : "highpass"; f.frequency.value = r === 1 ? 1800 : 7500;
      const g = c.createGain(); env(g, t, 0.001, r === 1 ? 0.55 : 0.18, r === 1 ? 0.18 : 0.045 + (s % 4 === 2 ? 0.08 : 0));
      n.connect(f).connect(g).connect(out); n.start(t, Math.random() * 0.5); n.stop(t + 0.3);
      if (r === 1) { const o = c.createOscillator(), g2 = c.createGain(); o.type = "triangle"; o.frequency.value = 185; env(g2, t, 0.001, 0.3, 0.08); o.connect(g2).connect(out); o.start(t); o.stop(t + 0.12); }
    } else {
      const lead = r === 4, g = c.createGain(), dur = (60 / knob.bpm) / (lead ? 2 : 1.6);
      for (const det of lead ? [-7, 7] : [0]) {
        const o = c.createOscillator(); o.type = lead ? "square" : "sawtooth";
        o.frequency.value = hz(notes[r][s], lead ? 293.66 : 73.42); o.detune.value = det;
        o.connect(g); o.start(t); o.stop(t + dur + 0.05);
      }
      env(g, t, 0.004, lead ? 0.09 : 0.32, dur);
      g.connect(lp);
      if (lead) { const send = c.createGain(); send.gain.value = 0.6; g.connect(send).connect(dly); }
    }
  };
  const preview = (r: number, s: number) => { setup(); if (ac!.state !== "running") ac!.resume(); if (pat[r][s]) voice(r, s, ac!.currentTime + 0.01); };

  // scheduler
  let step = 0, next = 0, timer = 0, playing = false;
  const queue: { s: number; t: number }[] = [];
  const tick = () => {
    const c = ac!, spb = 60 / knob.bpm / 4;
    while (next < c.currentTime + 0.12) {
      const sw = step % 2 === 1 ? spb * (knob.swing / 100) : 0;
      for (let r = 0; r < ROWS.length; r++) if (pat[r][step]) voice(r, step, next + sw);
      queue.push({ s: step, t: next + sw });
      next += spb; step = (step + 1) % 16;
    }
  };
  let shown = -1;
  const ui = () => {
    if (!playing) return;
    requestAnimationFrame(ui);
    const now = ac!.currentTime;
    while (queue.length && queue[0].t <= now) {
      const { s } = queue.shift()!;
      if (shown >= 0) cells.forEach((row) => row[shown].classList.remove("ph"));
      cells.forEach((row) => row[s].classList.add("ph")); shown = s;
    }
  };
  const start = async () => {
    setup(); await ac!.resume();
    playing = true; step = 0; next = ac!.currentTime + 0.06; queue.length = 0;
    timer = window.setInterval(tick, 25); tick(); ui();
    play.setAttribute("aria-pressed", "true"); play.querySelector("span")!.textContent = "Stop";
  };
  const stop = () => {
    playing = false; clearInterval(timer);
    if (shown >= 0) cells.forEach((row) => row[shown].classList.remove("ph"));
    shown = -1;
    play.setAttribute("aria-pressed", "false"); play.querySelector("span")!.textContent = "Play";
  };
  play.addEventListener("click", () => (playing ? stop() : start()));
  root.querySelector("[data-seq-vary]")!.addEventListener("click", vary);
  root.querySelector("[data-seq-clear]")!.addEventListener("click", () => { pat = pat.map((r) => r.map(() => false)); render(); });
  root.querySelectorAll<HTMLInputElement>("[data-knob]").forEach((inp) => {
    inp.addEventListener("input", () => {
      const k = inp.dataset.knob as keyof typeof knob;
      knob[k] = +inp.value;
      root.querySelector(`[data-out=${k}]`)!.textContent = inp.value;
      applyKnobs();
    });
  });
  document.addEventListener("visibilitychange", () => { if (document.hidden && playing) stop(); });

  // oscilloscope
  const sc = scope.getContext("2d")!;
  const buf = new Uint8Array(2048);
  const drawScope = () => {
    requestAnimationFrame(drawScope);
    const w = (scope.width = scope.clientWidth * 2), h = (scope.height = scope.clientHeight * 2);
    sc.clearRect(0, 0, w, h);
    sc.strokeStyle = "rgba(224,169,238,.12)"; sc.lineWidth = 1;
    for (let i = 1; i < 4; i++) { sc.beginPath(); sc.moveTo(0, (h * i) / 4); sc.lineTo(w, (h * i) / 4); sc.stroke(); }
    sc.beginPath();
    if (ac && playing) {
      an.getByteTimeDomainData(buf);
      for (let i = 0; i < 1024; i++) { const x = (i / 1023) * w, y = (buf[i] / 255) * h; i ? sc.lineTo(x, y) : sc.moveTo(x, y); }
    } else {
      const t = performance.now() / 900;
      for (let x = 0; x <= w; x += 4) { const y = h / 2 + Math.sin(x / 30 + t) * h * 0.08 * Math.sin(x / w * Math.PI); x ? sc.lineTo(x, y) : sc.moveTo(x, y); }
    }
    sc.strokeStyle = "#f3c46f"; sc.lineWidth = 3; sc.shadowColor = "#f3c46f"; sc.shadowBlur = 14; sc.stroke(); sc.shadowBlur = 0;
  };
  fresh(); build(); render();
  if (!reduce) requestAnimationFrame(drawScope); else drawScope();
}

const cv = document.querySelector<HTMLCanvasElement>("[data-hero]");
if (cv) ribbons(cv);
const seq = document.querySelector<HTMLElement>("[data-seq]");
if (seq) sequencer(seq);
