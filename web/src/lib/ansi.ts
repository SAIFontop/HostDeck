// eslint-disable-next-line no-control-regex
const ANSI = /\x1b\[[0-9;?]*[ -/]*[@-~]/g;
export const stripAnsi = (s: string) => s.replace(ANSI, '');

/** Colour plain log lines (no ANSI) by level keywords for xterm. */
export function colorize(line: string): string {
  if (line.includes('\x1b[')) return line;
  if (/\b(ERROR|SEVERE|FATAL|Exception)\b/.test(line)) return `\x1b[31m${line}\x1b[0m`;
  if (/\b(WARN|WARNING)\b/.test(line)) return `\x1b[33m${line}\x1b[0m`;
  if (/^\[HostDeck\]/.test(line)) return `\x1b[35m${line}\x1b[0m`;
  return line;
}
