/** Every cache the service worker makes starts with this; the kill switch clears them all. */
export const CACHE_PREFIX = "oas-";

/** The page a navigation the network can't answer gets in its place. */
export const OFFLINE_PATH = "/offline";
