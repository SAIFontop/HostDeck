import { useEffect, useRef } from 'react';
import uPlot from 'uplot';
import 'uplot/dist/uPlot.min.css';

function hexToRgba(hex: string, a: number) {
  const h = hex.replace('#', '');
  const n = parseInt(h.length === 3 ? h.split('').map((c) => c + c).join('') : h, 16);
  return `rgba(${(n >> 16) & 255},${(n >> 8) & 255},${n & 255},${a})`;
}

/**
 * Tiny live area chart (uPlot). `data` is [timestamps(sec), values].
 * Resizes with its container; y-range is fixed when `max` is given.
 */
export function Sparkline({
  data,
  color = '#6655E0',
  height = 44,
  max,
  min = 0,
  label,
}: {
  data: [number[], number[]];
  color?: string;
  height?: number;
  max?: number;
  min?: number;
  label: string;
}) {
  const el = useRef<HTMLDivElement>(null);
  const plot = useRef<uPlot | null>(null);

  useEffect(() => {
    const node = el.current;
    if (!node) return;
    const opts: uPlot.Options = {
      width: Math.max(10, node.clientWidth),
      height,
      padding: [4, 0, 0, 0],
      cursor: { show: false },
      legend: { show: false },
      select: { show: false, left: 0, top: 0, width: 0, height: 0 },
      scales: {
        x: { time: false },
        y: { range: (_u, dmin, dmax) => [min, max ?? Math.max(dmax * 1.15, dmin + 1, 1)] },
      },
      axes: [{ show: false }, { show: false }],
      series: [
        {},
        {
          stroke: color,
          width: 1.75,
          fill: (u: uPlot) => {
            const g = u.ctx.createLinearGradient(0, 0, 0, u.bbox.height);
            g.addColorStop(0, hexToRgba(color, 0.35));
            g.addColorStop(1, hexToRgba(color, 0));
            return g;
          },
          points: { show: false },
          paths: uPlot.paths.spline?.(),
        },
      ],
    };
    const u = new uPlot(opts, [[], []], node);
    plot.current = u;
    const ro = new ResizeObserver(() => u.setSize({ width: Math.max(10, node.clientWidth), height }));
    ro.observe(node);
    return () => {
      ro.disconnect();
      u.destroy();
      plot.current = null;
    };
  }, [color, height, max, min]);

  useEffect(() => {
    const [xs, ys] = data;
    // Pad to at least two points so a single sample still draws a flat line.
    const d: [number[], number[]] = xs.length === 1 ? [[xs[0] - 1, xs[0]], [ys[0], ys[0]]] : [xs, ys];
    plot.current?.setData(d);
  }, [data]);

  return <div ref={el} role="img" aria-label={label} className="w-full" style={{ height }} />;
}
