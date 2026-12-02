import { hex, unhex } from "./bytes";

export type Ed25519 = {
  /** "webcrypto" when the browser checks signatures itself, "noble" for the pinned pure-JS fallback. */
  engine: "webcrypto" | "noble";
  verify(publicKey: Uint8Array, message: Uint8Array, signature: Uint8Array): Promise<boolean>;
};

const bytes = (s: string) => unhex(s) as Uint8Array<ArrayBuffer>;

/** RFC 8032's first test vector, a signature of the empty message: a browser that checks it checks Ed25519. */
const PROBE = {
  pub: bytes("d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a"),
  sig: bytes("e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b"),
};

async function webcrypto(): Promise<Ed25519 | undefined> {
  const subtle = globalThis.crypto?.subtle;
  if (!subtle) return undefined;
  const keys = new Map<string, Promise<CryptoKey>>();
  const key = (pub: Uint8Array) => {
    const id = hex(pub);
    let k = keys.get(id);
    if (!k) {
      k = subtle.importKey("raw", new Uint8Array(pub), { name: "Ed25519" }, false, ["verify"]);
      keys.set(id, k);
    }
    return k;
  };
  const verify = async (pub: Uint8Array, msg: Uint8Array, sig: Uint8Array) => {
    if (pub.length !== 32 || sig.length !== 64) return false;
    try {
      return await subtle.verify({ name: "Ed25519" }, await key(pub), new Uint8Array(sig), new Uint8Array(msg));
    } catch {
      return false;
    }
  };
  try {
    const ok = await subtle.verify({ name: "Ed25519" }, await key(PROBE.pub), PROBE.sig, new Uint8Array());
    const bad = await subtle.verify({ name: "Ed25519" }, await key(PROBE.pub), PROBE.sig, new Uint8Array([0]));
    return ok && !bad ? { engine: "webcrypto", verify } : undefined;
  } catch {
    return undefined;
  }
}

async function noble(): Promise<Ed25519> {
  const ed = await import("@noble/ed25519");
  return {
    engine: "noble",
    verify: async (pub, msg, sig) => {
      try {
        return await ed.verifyAsync(sig, msg, pub, { zip215: false });
      } catch {
        return false;
      }
    },
  };
}

/** Ed25519 verification: WebCrypto's where the browser has it, else the pinned pure-JS one, loaded only then. */
export async function ed25519(prefer?: "noble"): Promise<Ed25519> {
  return (prefer === "noble" ? undefined : await webcrypto()) ?? noble();
}
