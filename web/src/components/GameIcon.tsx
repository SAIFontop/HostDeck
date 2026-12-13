import { clsx } from 'clsx';
import { useState } from 'react';

/**
 * Game artwork. When the blueprint has an official image (fetched once from the publisher and
 * cached by the backend) it is shown; otherwise, or if it fails to load, a tinted monogram tile.
 */
const ICONS: Record<string, { abbr: string; from: string; to: string; fg?: string }> = {
  minecraft: { abbr: 'MC', from: '#2f7d32', to: '#1b4d1e' },
  fabric: { abbr: 'FB', from: '#a68a5b', to: '#5b4a30' },
  forge: { abbr: 'FG', from: '#3e4a61', to: '#1f2633' },
  bedrock: { abbr: 'BE', from: '#4b5563', to: '#262b36' },
  velocity: { abbr: 'VL', from: '#1d7bb8', to: '#0f3f61' },
  fivem: { abbr: 'FM', from: '#f26b1d', to: '#8a3205' },
  redm: { abbr: 'RM', from: '#c0392b', to: '#5e1a13' },
  cs2: { abbr: 'CS', from: '#d4a017', to: '#6b4f05' },
  rust: { abbr: 'RS', from: '#cd412b', to: '#5c1b11' },
  palworld: { abbr: 'PW', from: '#21a0d6', to: '#0d4a66' },
  valheim: { abbr: 'VH', from: '#7a6a4f', to: '#3a3124' },
  ark: { abbr: 'AK', from: '#3f8f6f', to: '#1a4433' },
  zomboid: { abbr: 'PZ', from: '#8c1d1d', to: '#3b0b0b' },
  '7dtd': { abbr: '7D', from: '#a33b2a', to: '#4b1810' },
  terraria: { abbr: 'TR', from: '#3aa856', to: '#14532d' },
  satisfactory: { abbr: 'SF', from: '#f59e0b', to: '#7a4a05' },
  enshrouded: { abbr: 'EN', from: '#4f7fd6', to: '#1e3361' },
  gmod: { abbr: 'GM', from: '#1e88e5', to: '#0b3c6b' },
  steam: { abbr: 'ST', from: '#2a475e', to: '#171a21' },
};

function initials(name: string) {
  const words = name.replace(/[^A-Za-z0-9 ]/g, ' ').split(/\s+/).filter(Boolean);
  return ((words[0]?.[0] ?? '?') + (words[1]?.[0] ?? words[0]?.[1] ?? '')).toUpperCase();
}

type ArtProps = { icon?: string; name: string; image?: string; imageFit?: 'cover' | 'contain' };

function useArt(image?: string) {
  const [failed, setFailed] = useState<string | null>(null);
  return { src: image && failed !== image ? image : undefined, onError: () => setFailed(image ?? null) };
}

export function GameIcon({ icon, name, image, imageFit = 'cover', size = 40, className }: ArtProps & { size?: number; className?: string }) {
  const art = useArt(image);
  if (art.src)
    return (
      <span
        aria-hidden
        className={clsx('relative flex shrink-0 items-center justify-center overflow-hidden rounded-[10px] ring-1 ring-white/10 ring-inset', imageFit === 'contain' ? 'bg-[#1a1e27]' : 'bg-[#0f1117]', className)}
        style={{ width: size, height: size }}
      >
        <img
          src={art.src}
          alt=""
          loading="lazy"
          decoding="async"
          onError={art.onError}
          className={imageFit === 'contain' ? 'size-[78%] object-contain' : 'size-full object-cover'}
        />
      </span>
    );
  return <Monogram icon={icon} name={name} size={size} className={className} />;
}

/** Wide card artwork (Steam header ratio 460×215). */
export function GameBanner({ icon, name, image, imageFit = 'cover', className }: ArtProps & { className?: string }) {
  const art = useArt(image);
  const meta = icon ? ICONS[icon] : undefined;
  return (
    <span
      aria-hidden
      className={clsx('relative block aspect-[460/215] w-full overflow-hidden', className)}
      style={{ background: art.src && imageFit === 'contain' ? 'radial-gradient(circle at 50% 40%, #232836, #12151c)' : meta ? `linear-gradient(135deg, ${meta.from}, ${meta.to})` : 'linear-gradient(135deg,#2b2f3b,#1a1e27)' }}
    >
      {art.src ? (
        <img
          src={art.src}
          alt=""
          loading="lazy"
          decoding="async"
          onError={art.onError}
          className={imageFit === 'contain' ? 'absolute inset-0 m-auto h-[62%] w-[62%] object-contain' : 'absolute inset-0 size-full object-cover'}
        />
      ) : (
        <span className="absolute inset-0 flex items-center justify-center text-3xl font-bold tracking-tight text-white/90 [text-shadow:0_1px_2px_rgba(0,0,0,.35)]">
          {meta?.abbr ?? initials(name)}
        </span>
      )}
      <span className="pointer-events-none absolute inset-x-0 bottom-0 h-1/3 bg-gradient-to-t from-black/35 to-transparent" />
    </span>
  );
}

function Monogram({ icon, name, size, className }: { icon?: string; name: string; size: number; className?: string }) {
  const meta = icon ? ICONS[icon] : undefined;
  const abbr = meta?.abbr ?? initials(name);
  return (
    <span
      aria-hidden
      className={clsx('relative flex shrink-0 items-center justify-center overflow-hidden rounded-[10px] font-bold text-white/95 ring-1 ring-white/10 ring-inset', className)}
      style={{
        width: size,
        height: size,
        fontSize: Math.round(size * 0.32),
        letterSpacing: '-0.02em',
        background: meta ? `linear-gradient(135deg, ${meta.from}, ${meta.to})` : 'linear-gradient(135deg,#2b2f3b,#1a1e27)',
        textShadow: '0 1px 2px rgba(0,0,0,.35)',
      }}
    >
      <span className="pointer-events-none absolute inset-0 bg-[radial-gradient(circle_at_30%_20%,rgba(255,255,255,.22),transparent_60%)]" />
      <span className="relative">{abbr}</span>
    </span>
  );
}

export function Logo({ size = 30, className }: { size?: number; className?: string }) {
  return (
    <span
      className={clsx('flex shrink-0 items-center justify-center rounded-lg bg-accent shadow-[0_4px_14px_-4px_rgba(102,85,224,.9)]', className)}
      style={{ width: size, height: size }}
      aria-hidden
    >
      <svg width={size * 0.6} height={size * 0.6} viewBox="0 0 24 24" fill="none" stroke="#fff" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round">
        <path d="M4 7l8-4 8 4-8 4z" />
        <path d="M4 12l8 4 8-4" />
        <path d="M4 17l8 4 8-4" />
      </svg>
    </span>
  );
}
