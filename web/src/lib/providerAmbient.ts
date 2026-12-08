export interface AmbientRgb {
  r: number;
  g: number;
  b: number;
  rgb: string;
}

const DEFAULT_RGB: AmbientRgb = { r: 212, g: 212, b: 216, rgb: "212, 212, 216" };
const sampledCache = new Map<string, AmbientRgb>();
let sharedCanvas: HTMLCanvasElement | null = null;

function formatRgb(r: number, g: number, b: number): AmbientRgb {
  const cr = Math.max(0, Math.min(255, Math.round(r)));
  const cg = Math.max(0, Math.min(255, Math.round(g)));
  const cb = Math.max(0, Math.min(255, Math.round(b)));
  return { r: cr, g: cg, b: cb, rgb: `${cr}, ${cg}, ${cb}` };
}

function liftForDarkSurface(r: number, g: number, b: number): AmbientRgb {
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const sat = max === 0 ? 0 : (max - min) / max;

  // Monochrome near-black/near-white looks best as crisp slate-silver on obsidian.
  if (sat < 0.12 && (max < 72 || min > 235)) {
    return DEFAULT_RGB;
  }

  // Lift very dark chromatic tones so ambient glow remains discernible on #111114.
  if (max > 0 && max < 108) {
    const scale = 128 / max;
    return formatRgb(r * scale, g * scale, b * scale);
  }

  return formatRgb(r, g, b);
}

export function parseHexAmbient(hex?: string): AmbientRgb {
  if (!hex) return DEFAULT_RGB;
  const clean = hex.trim().replace(/^#/, "");
  let r = 0;
  let g = 0;
  let b = 0;

  if (clean.length === 3 || clean.length === 4) {
    r = parseInt(clean[0] + clean[0], 16);
    g = parseInt(clean[1] + clean[1], 16);
    b = parseInt(clean[2] + clean[2], 16);
  } else if (clean.length === 6 || clean.length === 8) {
    r = parseInt(clean.slice(0, 2), 16);
    g = parseInt(clean.slice(2, 4), 16);
    b = parseInt(clean.slice(4, 6), 16);
  } else {
    return DEFAULT_RGB;
  }

  if (Number.isNaN(r) || Number.isNaN(g) || Number.isNaN(b)) {
    return DEFAULT_RGB;
  }
  return liftForDarkSurface(r, g, b);
}

export function getCachedAmbient(iconSrc: string | null): AmbientRgb | null {
  if (!iconSrc) return null;
  return sampledCache.get(iconSrc) ?? null;
}

export function sampleIconAmbient(
  img: HTMLImageElement,
  iconSrc: string,
  fallbackHex?: string,
): AmbientRgb {
  const cached = sampledCache.get(iconSrc);
  if (cached) return cached;

  const fallback = parseHexAmbient(fallbackHex);
  if (typeof document === "undefined" || img.naturalWidth === 0 || img.naturalHeight === 0) {
    return fallback;
  }

  try {
    if (!sharedCanvas) {
      sharedCanvas = document.createElement("canvas");
      sharedCanvas.width = 24;
      sharedCanvas.height = 24;
    }
    const ctx = sharedCanvas.getContext("2d", { willReadFrequently: true });
    if (!ctx) return fallback;

    ctx.clearRect(0, 0, 24, 24);
    ctx.drawImage(img, 0, 0, 24, 24);
    const { data } = ctx.getImageData(0, 0, 24, 24);

    const buckets = new Map<
      number,
      { weight: number; rSum: number; gSum: number; bSum: number; count: number }
    >();

    for (let i = 0; i < data.length; i += 4) {
      const a = data[i + 3];
      if (a < 80) continue;
      const r = data[i];
      const g = data[i + 1];
      const b = data[i + 2];

      const max = Math.max(r, g, b);
      const min = Math.min(r, g, b);
      const sat = max === 0 ? 0 : (max - min) / max;

      // Skip pure black/dark or white/near-white background pixels when seeking icon accent
      if (sat < 0.14 && (max < 42 || min > 235)) continue;

      const qr = r >> 4;
      const qg = g >> 4;
      const qb = b >> 4;
      const key = (qr << 8) | (qg << 4) | qb;

      const weight = (a / 255) * (0.15 + sat * sat * 2.5) * (max / 255);
      const cur = buckets.get(key);
      if (cur) {
        cur.weight += weight;
        cur.rSum += r * weight;
        cur.gSum += g * weight;
        cur.bSum += b * weight;
        cur.count += 1;
      } else {
        buckets.set(key, { weight, rSum: r * weight, gSum: g * weight, bSum: b * weight, count: 1 });
      }
    }

    let best: { weight: number; rSum: number; gSum: number; bSum: number } | null = null;
    for (const entry of buckets.values()) {
      if (!best || entry.weight > best.weight) {
        best = entry;
      }
    }

    if (!best || best.weight <= 0) {
      sampledCache.set(iconSrc, fallback);
      return fallback;
    }

    const r = best.rSum / best.weight;
    const g = best.gSum / best.weight;
    const b = best.bSum / best.weight;
    const max = Math.max(r, g, b);
    const min = Math.min(r, g, b);
    const sat = max === 0 ? 0 : (max - min) / max;

    // If the icon image is effectively grayscale, defer to chromatic fallback if available.
    const result = sat < 0.14 ? fallback : liftForDarkSurface(r, g, b);
    sampledCache.set(iconSrc, result);
    return result;
  } catch {
    return fallback;
  }
}
