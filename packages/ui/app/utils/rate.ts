// Speed and time left for transfers the browser runs itself (the Go core
// reports its own). Same rules as the core: a rolling speed over the last
// 5 s, an average since the run started, nothing before 2 s of data.
import { formatBytes } from "./bytes";

/** Speed fields as the core reports them (bytes per second, seconds). */
export interface Rate {
  bytesPerSecond?: number;
  averageBytesPerSecond?: number;
  etaSeconds?: number;
}

const WINDOW = 5000;
const WARMUP = 2000;

export class RateMeter {
  private start = 0;
  private base = 0;
  private samples: [t: number, bytes: number][] = [];

  /** Forget the run (paused, or failed): the next add starts a new one. */
  reset() {
    this.start = 0;
    this.samples = [];
  }

  /** Records bytes done at now (ms). */
  add(now: number, bytes: number) {
    if (!this.start) [this.start, this.base] = [now, bytes];
    this.samples.push([now, bytes]);
    while (this.samples.length > 1 && now - this.samples[1]![0] >= WINDOW) this.samples.shift();
  }

  /** Speed and time left towards total, or {} during the warm-up. */
  read(now: number, total: number): Rate {
    if (!this.start || now - this.start < WARMUP || this.samples.length < 2) return {};
    const [t0, n0] = this.samples[0]!;
    const n = this.samples.at(-1)![1];
    const rolling = now > t0 ? ((n - n0) * 1000) / (now - t0) : 0;
    const average = ((n - this.base) * 1000) / (now - this.start);
    const left = total - n;
    return { bytesPerSecond: rolling, averageBytesPerSecond: average, etaSeconds: left > 0 && rolling > 0 ? Math.ceil(left / rolling) : undefined };
  }

  /** The average over the whole run, warm-up or not (a finished transfer). */
  average(now: number): number | undefined {
    if (!this.start || now <= this.start || !this.samples.length) return undefined;
    return ((this.samples.at(-1)![1] - this.base) * 1000) / (now - this.start);
  }
}

/** Seconds as M:SS or H:MM:SS. */
export function formatClock(s: number): string {
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const ss = String(Math.floor(s % 60)).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${ss}` : `${m}:${ss}`;
}

export const formatSpeed = (bps: number) => formatBytes(Math.round(bps));
