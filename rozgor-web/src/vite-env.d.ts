/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** `1` enables the in-memory API fake (development only; never in a production build). */
  readonly VITE_API_MOCK?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
