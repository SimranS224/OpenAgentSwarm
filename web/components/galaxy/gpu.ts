const SOFTWARE = /swiftshader|llvmpipe|softpipe|software|basic render/i;

/** Whether a context draws on the CPU, as a machine with no GPU or a blocked one does, at a few frames a second. */
export function software(gl: WebGL2RenderingContext) {
  let name = String(gl.getParameter(gl.RENDERER));
  if (/^webkit webgl$/i.test(name)) {
    const info = gl.getExtension("WEBGL_debug_renderer_info");
    if (info) name = String(gl.getParameter(info.UNMASKED_RENDERER_WEBGL));
  }
  return SOFTWARE.test(name);
}

/** The same question as `software`, asked in a worker of its own; it posts true, false, or null when it can't tell. */
const PROBE = `
let ok = null;
if (typeof OffscreenCanvas !== "undefined") {
  const gl = new OffscreenCanvas(1, 1).getContext("webgl2", { failIfMajorPerformanceCaveat: true, powerPreference: "high-performance" });
  if (!gl) ok = false;
  else {
    let name = String(gl.getParameter(gl.RENDERER));
    if (/^webkit webgl$/i.test(name)) {
      const info = gl.getExtension("WEBGL_debug_renderer_info");
      if (info) name = String(gl.getParameter(info.UNMASKED_RENDERER_WEBGL));
    }
    ok = !new RegExp(${JSON.stringify(SOFTWARE.source)}, "i").test(name);
    gl.getExtension("WEBGL_lose_context")?.loseContext();
  }
}
postMessage(ok);
`;

/**
 * Whether this machine draws WebGL 2 on a GPU, asked in a worker: a software renderer can take seconds to make its
 * first context, which on the page's own thread would freeze it. Undefined where a worker can't tell (no
 * OffscreenCanvas, no workers, a policy that forbids them); the engine then asks again on its own canvas. A worker that
 * takes too long says no. The worker is built from a string, as bundlers' worker support isn't needed for six lines.
 */
export function hardware(): Promise<boolean | undefined> {
  return new Promise((done) => {
    let worker: Worker;
    const url = URL.createObjectURL(new Blob([PROBE], { type: "text/javascript" }));
    try {
      worker = new Worker(url);
    } catch {
      URL.revokeObjectURL(url);
      return done(undefined);
    }
    const finish = (v: boolean | undefined) => {
      window.clearTimeout(late);
      worker.terminate();
      URL.revokeObjectURL(url);
      done(v);
    };
    const late = window.setTimeout(() => finish(false), 5000);
    worker.onmessage = (e: MessageEvent<boolean | null>) => finish(e.data ?? undefined);
    worker.onerror = () => finish(undefined);
  });
}
