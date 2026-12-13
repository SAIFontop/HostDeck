/// <reference types="vite/client" />

declare const __PANEL_VERSION__: string;
declare const __BUILD_TIME__: string;

interface ImportMetaEnv {
  readonly VITE_MOCK?: string;
}
