// Types shared by the web and desktop apps. Wire types mirror the Go
// definitions (core/pkg/proto, server/internal/server); keep them in step.

/** A server's limits, from GET /v1/config; 0 means none. */
export interface Limits {
  session_bytes: number;
  day_bytes: number;
  bandwidth_bytes_per_second: number;
  concurrent_relays: number;
  relay_ttl_seconds: number;
  requests_per_minute: number;
  drop_ttl_seconds: number;
  drop_storage_bytes: number;
}

/** GET /v1/config: what any client may read about a server. */
export interface PublicConfig {
  profile: "self-host" | "demo";
  version: string;
  token_required: boolean;
  /** Whether the server answers STUN (for direct connections). */
  stun: boolean;
  limits: Limits;
}
