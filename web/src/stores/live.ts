import { create } from 'zustand';
import type { Stats, SystemInfo } from '@/api/types';

const MAX = 60;

export type SeriesPoint = { t: number; v: number };

type LiveState = {
  connected: boolean;
  system: SystemInfo | null;
  cpuHistory: SeriesPoint[];
  memHistory: SeriesPoint[];
  /** Per-server stats history, fed by both WebSockets. */
  serverHistory: Record<string, { t: number; cpu: number; mem: number; players: number }[]>;
  setConnected: (c: boolean) => void;
  pushSystem: (s: SystemInfo) => void;
  pushServerStats: (id: string, s: Stats) => void;
};

const cap = <T>(arr: T[], item: T) => {
  const next = arr.length >= MAX ? arr.slice(arr.length - MAX + 1) : arr.slice();
  next.push(item);
  return next;
};

export const useLive = create<LiveState>((set) => ({
  connected: false,
  system: null,
  cpuHistory: [],
  memHistory: [],
  serverHistory: {},
  setConnected: (connected) => set({ connected }),
  pushSystem: (system) =>
    set((st) => {
      const t = Date.now() / 1000;
      return {
        system,
        cpuHistory: cap(st.cpuHistory, { t, v: system.cpu.usage }),
        memHistory: cap(st.memHistory, { t, v: (system.memory.usedMB / Math.max(1, system.memory.totalMB)) * 100 }),
      };
    }),
  pushServerStats: (id, s) =>
    set((st) => {
      const t = Date.now() / 1000;
      const prev = st.serverHistory[id] ?? [];
      const last = prev[prev.length - 1];
      // Both sockets may report the same sample; keep one per second.
      if (last && t - last.t < 1) return st;
      return {
        serverHistory: {
          ...st.serverHistory,
          [id]: cap(prev, { t, cpu: s.cpu, mem: s.memoryMB, players: s.players }),
        },
      };
    }),
}));
