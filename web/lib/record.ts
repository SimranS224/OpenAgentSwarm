/** Turning a canvas animation into a video file in the browser: MP4 through WebCodecs, or whatever MediaRecorder makes. */

export type Job = {
  canvas: HTMLCanvasElement;
  frames: number;
  fps: number;
  /** Draws frame i on the canvas. */
  draw: (i: number) => void;
  /** Called after each frame is drawn, with how many are done. */
  progress: (done: number) => void;
  signal: AbortSignal;
};

export class Cancelled extends Error {}

/**
 * Whether this browser can encode H.264 at this size, the MP4 that X, LinkedIn and phones all play. It asks WebCodecs
 * directly, so the muxer loads only when a video is made.
 */
export async function canMakeMp4(w: number, h: number): Promise<boolean> {
  if (typeof VideoEncoder === "undefined" || typeof VideoFrame === "undefined") return false;
  for (const codec of ["avc1.640028", "avc1.4d0028", "avc1.42e028"])
    if ((await VideoEncoder.isConfigSupported({ codec, width: w, height: h, framerate: 30, bitrate: 8_000_000 })).supported) return true;
  return false;
}

/** The type MediaRecorder records a canvas in here: WebM where it can, else the MP4 Safari makes. */
export function recorderType(): { mime: string; ext: "webm" | "mp4" } | undefined {
  if (typeof MediaRecorder === "undefined" || typeof HTMLCanvasElement.prototype.captureStream !== "function") return undefined;
  for (const mime of ["video/webm;codecs=vp9", "video/webm;codecs=vp8", "video/webm", "video/mp4;codecs=avc1", "video/mp4"])
    if (MediaRecorder.isTypeSupported(mime)) return { mime, ext: mime.startsWith("video/webm") ? "webm" : "mp4" };
  return undefined;
}

/** Encodes every frame as fast as the machine allows, with exact timestamps; a hidden tab doesn't stall it. */
export async function encodeMp4(job: Job): Promise<Blob> {
  const { BufferTarget, CanvasSource, Mp4OutputFormat, Output, QUALITY_HIGH } = await import("mediabunny");
  const output = new Output({ format: new Mp4OutputFormat({ fastStart: "in-memory" }), target: new BufferTarget() });
  const source = new CanvasSource(job.canvas, { codec: "avc", quality: QUALITY_HIGH, keyFrameInterval: 2, latencyMode: "quality" });
  output.addVideoTrack(source, { frameRate: job.fps });
  await output.start();
  try {
    for (let i = 0; i < job.frames; i++) {
      if (job.signal.aborted) throw new Cancelled();
      job.draw(i);
      await source.add(i / job.fps, 1 / job.fps);
      job.progress(i + 1);
      // Let the page paint and answer clicks between frames.
      if (i % 4 === 3) await new Promise((r) => setTimeout(r, 0));
    }
    await output.finalize();
  } catch (e) {
    if (output.state !== "finalized" && output.state !== "canceled") await output.cancel().catch(() => {});
    throw e;
  }
  const buf = output.target.buffer;
  if (!buf) throw new Error("the encoder gave no data");
  return new Blob([buf], { type: "video/mp4" });
}

/**
 * Records the animation as it plays, in real time: MediaRecorder stamps frames by the clock. A hidden tab pauses the
 * recording and the animation together, so the video has no gap.
 */
export function recordLive(job: Job, mime: string): Promise<Blob> {
  return new Promise((resolve, reject) => {
    // Frames are handed over one by one where the browser allows it, else captured as the canvas changes.
    const manual = typeof CanvasCaptureMediaStreamTrack !== "undefined" && "requestFrame" in CanvasCaptureMediaStreamTrack.prototype;
    const stream = job.canvas.captureStream(manual ? 0 : job.fps);
    const track = stream.getVideoTracks()[0] as MediaStreamTrack & { requestFrame?: () => void };
    const rec = new MediaRecorder(stream, { mimeType: mime, videoBitsPerSecond: 10_000_000 });
    const chunks: Blob[] = [];
    const step = 1000 / job.fps;
    let drawn = -1;
    let start = 0;
    let paused = 0;
    let pausedAt = 0;
    let raf = 0;
    let done = false;
    const stop = () => {
      cancelAnimationFrame(raf);
      document.removeEventListener("visibilitychange", onVisible);
      job.signal.removeEventListener("abort", onAbort);
    };
    const onAbort = () => {
      done = true;
      stop();
      rec.onstop = () => reject(new Cancelled());
      if (rec.state !== "inactive") rec.stop();
      else reject(new Cancelled());
      stream.getTracks().forEach((t) => t.stop());
    };
    const onVisible = () => {
      if (done) return;
      if (document.visibilityState === "hidden" && rec.state === "recording") {
        rec.pause();
        pausedAt = performance.now();
        cancelAnimationFrame(raf);
      } else if (document.visibilityState === "visible" && rec.state === "paused") {
        paused += performance.now() - pausedAt;
        rec.resume();
        raf = requestAnimationFrame(frame);
      }
    };
    const frame = (now: number) => {
      if (done) return;
      const want = Math.min(job.frames - 1, Math.floor((now - start - paused) / step));
      if (want > drawn) {
        while (drawn < want) job.draw(++drawn);
        track.requestFrame?.();
        job.progress(drawn + 1);
      }
      if (drawn >= job.frames - 1 && now - start - paused >= job.frames * step) {
        done = true;
        stop();
        rec.stop();
        return;
      }
      raf = requestAnimationFrame(frame);
    };
    rec.ondataavailable = (e) => e.data.size && chunks.push(e.data);
    rec.onstop = () => {
      stream.getTracks().forEach((t) => t.stop());
      withDuration(new Blob(chunks, { type: mime.split(";")[0] })).then(resolve);
    };
    rec.onerror = () => {
      done = true;
      stop();
      reject(new Error("the browser's recorder stopped"));
    };
    job.signal.addEventListener("abort", onAbort);
    document.addEventListener("visibilitychange", onVisible);
    job.draw(++drawn);
    rec.start(1000);
    track.requestFrame?.();
    start = performance.now();
    raf = requestAnimationFrame(frame);
  });
}

/** MediaRecorder writes WebM without a duration, which players can't seek; copied into a new file, packets untouched, it has one. */
async function withDuration(blob: Blob): Promise<Blob> {
  if (blob.type !== "video/webm") return blob;
  try {
    const { BlobSource, BufferTarget, Conversion, Input, Output, WEBM, WebMOutputFormat } = await import("mediabunny");
    const output = new Output({ format: new WebMOutputFormat(), target: new BufferTarget() });
    const c = await Conversion.init({ input: new Input({ formats: [WEBM], source: new BlobSource(blob) }), output });
    if (!c.isValid) return blob;
    await c.execute();
    return output.target.buffer ? new Blob([output.target.buffer], { type: "video/webm" }) : blob;
  } catch {
    return blob;
  }
}
