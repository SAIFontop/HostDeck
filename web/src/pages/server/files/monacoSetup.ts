// Load Monaco from the bundle (no CDN): HostDeck runs offline on the customer's machine.
import { loader } from '@monaco-editor/react';
import * as monaco from 'monaco-editor/editor/editor.api';
import 'monaco-editor/basic-languages/monaco.contribution';
import 'monaco-editor/language/json/monaco.contribution';
import EditorWorker from 'monaco-editor/editor/editor.worker?worker';
import JsonWorker from 'monaco-editor/language/json/json.worker?worker';

self.MonacoEnvironment = {
  getWorker(_id: string, label: string) {
    if (label === 'json') return new JsonWorker();
    return new EditorWorker();
  },
};

monaco.editor.defineTheme('hostdeck', {
  base: 'vs-dark',
  inherit: true,
  rules: [
    { token: 'comment', foreground: '6B7387', fontStyle: 'italic' },
    { token: 'string', foreground: '86EFAC' },
    { token: 'number', foreground: 'FBBF24' },
    { token: 'keyword', foreground: 'A99FF7' },
    { token: 'key', foreground: '93C5FD' },
    { token: 'type', foreground: '67E8F9' },
  ],
  colors: {
    'editor.background': '#08090D',
    'editor.foreground': '#E6E8EE',
    'editorLineNumber.foreground': '#3A4150',
    'editorLineNumber.activeForeground': '#8A92A6',
    'editor.lineHighlightBackground': '#12151C',
    'editor.selectionBackground': '#6655E055',
    'editor.inactiveSelectionBackground': '#6655E030',
    'editorCursor.foreground': '#A99FF7',
    'editorIndentGuide.background1': '#1E222C',
    'editorWidget.background': '#12151C',
    'editorWidget.border': '#262B36',
    'input.background': '#0F1117',
    'scrollbarSlider.background': '#2B313D80',
    'scrollbarSlider.hoverBackground': '#3A4150AA',
  },
});

loader.config({ monaco });

const EXT_LANG: Record<string, string> = {
  json: 'json',
  js: 'javascript',
  mjs: 'javascript',
  ts: 'typescript',
  lua: 'lua',
  yml: 'yaml',
  yaml: 'yaml',
  toml: 'ini',
  ini: 'ini',
  cfg: 'ini',
  conf: 'ini',
  properties: 'ini',
  xml: 'xml',
  html: 'html',
  css: 'css',
  md: 'markdown',
  sh: 'shell',
  bat: 'bat',
  cmd: 'bat',
  ps1: 'powershell',
  py: 'python',
  sql: 'sql',
  java: 'java',
  cs: 'csharp',
};

export function languageFor(name: string): string {
  const ext = name.split('.').pop()?.toLowerCase() ?? '';
  return EXT_LANG[ext] ?? 'plaintext';
}
