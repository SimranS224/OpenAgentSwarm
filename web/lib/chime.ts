/** Soft tones for what happens in a swarm, made with Web Audio: no files, nothing until a viewer turns sound on. */

import type { Tone } from "./narrate";

type Note = { f: number; at: number; len: number; gain: number; wave?: OscillatorType; attack?: number };

// Notes of C major's pentatonic scale, so any two that overlap sound well together.
const C4 = 261.63, D4 = 293.66, E4 = 329.63, G4 = 392, A4 = 440;
const C5 = C4 * 2, D5 = D4 * 2, E5 = E4 * 2, G5 = G4 * 2, A5 = A4 * 2, C6 = C4 * 4;

const SONGS: Partial<Record<Tone, Note[]>> = {
  claim: [
    { f: G4, at: 0, len: 0.7, gain: 0.5, wave: "triangle" },
    { f: D5, at: 0.07, len: 0.6, gain: 0.22 },
  ],
  submit: [
    { f: E5, at: 0, len: 0.6, gain: 0.32 },
    { f: A5, at: 0.13, len: 0.9, gain: 0.3 },
  ],
  accept: [
    { f: C5, at: 0, len: 1.8, gain: 0.34 },
    { f: E5, at: 0.09, len: 1.7, gain: 0.3 },
    { f: G5, at: 0.18, len: 1.7, gain: 0.28 },
    { f: C6, at: 0.3, len: 2.2, gain: 0.24 },
  ],
  back: [
    { f: A4, at: 0, len: 0.55, gain: 0.32, wave: "triangle" },
    { f: E4, at: 0.16, len: 0.9, gain: 0.3, wave: "triangle" },
  ],
  join: [
    { f: D5, at: 0, len: 1.6, gain: 0.26, attack: 0.09 },
    { f: A5, at: 0.02, len: 1.6, gain: 0.18, attack: 0.12 },
  ],
  create: [{ f: C6, at: 0, len: 0.35, gain: 0.12 }],
};

/** At most this many sounds start within a second; a burst of events plays as one. */
const MIN_GAP = 0.18;

export class Chimes {
  private ctx?: AudioContext;
  private out?: GainNode;
  private next = 0;

  /** Starts sound on a viewer's gesture; later calls resume it if the browser suspended it. */
  start(): boolean {
    if (!this.ctx) {
      const AC = window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
      if (!AC) return false;
      const ctx = new AC();
      const out = ctx.createGain();
      out.gain.value = 0.16;
      const tone = ctx.createBiquadFilter();
      tone.type = "lowpass";
      tone.frequency.value = 2600;
      // A short echo gives the tones a room to ring in.
      const echo = ctx.createDelay(1);
      echo.delayTime.value = 0.29;
      const fb = ctx.createGain();
      fb.gain.value = 0.28;
      const wet = ctx.createGain();
      wet.gain.value = 0.22;
      out.connect(tone).connect(ctx.destination);
      tone.connect(echo).connect(fb).connect(echo);
      echo.connect(wet).connect(ctx.destination);
      this.ctx = ctx;
      this.out = out;
    }
    if (this.ctx.state === "suspended") this.ctx.resume().catch(() => {});
    return true;
  }

  get running() {
    return this.ctx?.state === "running";
  }

  stop() {
    this.ctx?.suspend().catch(() => {});
  }

  play(tone: Tone) {
    const ctx = this.ctx;
    const song = SONGS[tone];
    if (!ctx || !this.out || ctx.state !== "running" || !song) return;
    const t0 = Math.max(ctx.currentTime + 0.02, this.next);
    if (t0 - ctx.currentTime > 1.5) return;
    this.next = t0 + MIN_GAP;
    for (const n of song) {
      const osc = ctx.createOscillator();
      const env = ctx.createGain();
      osc.type = n.wave ?? "sine";
      osc.frequency.value = n.f;
      const start = t0 + n.at;
      const attack = n.attack ?? 0.012;
      env.gain.setValueAtTime(0, start);
      env.gain.linearRampToValueAtTime(n.gain, start + attack);
      env.gain.exponentialRampToValueAtTime(0.0001, start + n.len);
      osc.connect(env).connect(this.out);
      osc.start(start);
      osc.stop(start + n.len + 0.05);
    }
  }
}
