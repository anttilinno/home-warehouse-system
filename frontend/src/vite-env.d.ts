/// <reference types="vite/client" />

// Build-time env flags (Phase 05 Plan 04). VITE_AUTHELIA_ENABLED gates the
// Authelia SSO button on the login/register surfaces; the SPA reads the literal
// string "true" (Vite injects env vars as strings).
interface ImportMetaEnv {
  readonly VITE_AUTHELIA_ENABLED?: string;
  // Git short sha baked in at image build (APP_VERSION); "dev" locally.
  readonly VITE_APP_VERSION?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
