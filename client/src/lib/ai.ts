// Content creation runs on the server. The browser sends the user's idea
// and options and renders what comes back; prompts, AI keys, quality checks
// and platform limits all live in the Go server (server/internal/ai).
import api, { getBaseURL } from "@/lib/api";
import type { PlatformId } from "@/lib/platforms";

export type Tone = "professional" | "conversational" | "storytelling" | "bold";
export type Goal = "lesson" | "announce" | "hire" | "promote" | "discussion";
export type Length = "short" | "standard" | "long";
export type RewriteAction = "shorter" | "punchier" | "personal" | "professional";

export interface AIOptions {
  idea: string;
  tone?: Tone | "";
  goal?: Goal | "";
  length?: Length;
  audience?: string;
  emoji?: boolean;
  links?: string[];
  imageCounts?: Partial<Record<PlatformId, number>>;
  documentCount?: number;
  subreddits?: string[];
}

export interface Problem {
  code: string;
  message: string;
  severity: "error" | "warning";
}

export interface Subreddit {
  name: string;
  reason: string;
  fromNotes: boolean;
  suggested: boolean;
}

export interface Variant {
  angle: string;
  why: string;
  hook: string;
  body: string;
  hashtags: string[];
  firstComment: string;
  /** The post exactly as it would be published (Reddit: the body). */
  text: string;
  charCount: number;
  title?: string;
  thread?: string[];
  altText?: string;
  hashtagPlacement?: "caption" | "firstComment";
  subreddits?: Subreddit[];
  checks: { passed: boolean; fixed: boolean; problems: Problem[] };
}

export interface PlatformResult {
  platform: PlatformId;
  variants: Variant[];
  warnings: string[];
  promptVersion: string;
  provider: string;
  model: string;
  fixPass: boolean;
}

export interface AIQuota {
  plan: string;
  used: number;
  limit: number | null;
  remaining: number | null;
  window: string;
}

const AI_TIMEOUT = 180000;

export async function rewrite(
  options: AIOptions,
  platform: PlatformId,
  action: RewriteAction,
  draft: { text: string; title?: string }
) {
  const imageCount = options.imageCounts?.[platform] ?? 0;
  const { data } = await api.post(
    "/ai/rewrite",
    { ...options, platform, imageCount, action, draft },
    { timeout: AI_TIMEOUT }
  );
  return data as { success: boolean; result: PlatformResult; aiQuota: AIQuota };
}

export const TONES: { value: Tone; label: string }[] = [
  { value: "professional", label: "Professional" },
  { value: "conversational", label: "Conversational" },
  { value: "storytelling", label: "Storytelling" },
  { value: "bold", label: "Bold" },
];

export const GOALS: { value: Goal; label: string }[] = [
  { value: "lesson", label: "Share a lesson" },
  { value: "announce", label: "Announce something" },
  { value: "hire", label: "Hire" },
  { value: "promote", label: "Promote" },
  { value: "discussion", label: "Start a discussion" },
];

export const LENGTHS: { value: Length; label: string }[] = [
  { value: "short", label: "Short" },
  { value: "standard", label: "Standard" },
  { value: "long", label: "Long" },
];

export const REWRITES: { value: RewriteAction; label: string }[] = [
  { value: "shorter", label: "Shorter" },
  { value: "punchier", label: "Punchier" },
  { value: "personal", label: "More personal" },
  { value: "professional", label: "More professional" },
];

export interface StreamHandlers {
  /** The visible text of variant slot `index` so far. */
  delta?: (platform: PlatformId, index: number, text: string) => void;
  /** A variant that has been through the server's quality gate. */
  variant?: (platform: PlatformId, index: number, variant: Variant) => void;
  /** Every variant of a platform (sorted, best first). */
  result?: (platform: PlatformId, result: PlatformResult) => void;
  error?: (platform: PlatformId, message: string) => void;
  done?: (quota: AIQuota | null, errors: Partial<Record<PlatformId, string>>) => void;
}

export class AIRequestError extends Error {
  status: number;
  data: Record<string, unknown>;
  constructor(message: string, status: number, data: Record<string, unknown>) {
    super(message);
    this.status = status;
    this.data = data;
  }
}

/**
 * POST /ai/generate/stream: variants arrive as server-sent events while the
 * server writes them (fetch, because EventSource cannot POST).
 */
export async function streamGenerate(
  options: AIOptions,
  platforms: PlatformId[],
  on: StreamHandlers,
  extra: { kind?: "regenerate"; avoidHooks?: string[] } = {},
  signal?: AbortSignal
) {
  const token = localStorage.getItem("authToken");
  const res = await fetch(`${getBaseURL()}/ai/generate/stream`, {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Accept: "text/event-stream",
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    body: JSON.stringify({ ...options, platforms, ...extra }),
    signal,
  });
  if (!res.ok || !res.body) {
    const data = await res.json().catch(() => ({}));
    throw new AIRequestError(data.message || `Request failed (${res.status})`, res.status, data);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = "";
  const dispatch = (block: string) => {
    let event = "";
    let data = "";
    for (const line of block.split("\n")) {
      if (line.startsWith("event: ")) event = line.slice(7);
      else if (line.startsWith("data: ")) data += line.slice(6);
    }
    if (!event || !data) return;
    const d = JSON.parse(data);
    if (event === "delta") on.delta?.(d.platform, d.index, d.text);
    else if (event === "variant") on.variant?.(d.platform, d.index, d.variant);
    else if (event === "result") on.result?.(d.platform, d.result);
    else if (event === "error") on.error?.(d.platform, d.message);
    else if (event === "done") on.done?.(d.aiQuota ?? null, d.errors ?? {});
  };
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let i: number;
    while ((i = buffer.indexOf("\n\n")) >= 0) {
      dispatch(buffer.slice(0, i));
      buffer = buffer.slice(i + 2);
    }
  }
  if (buffer.trim()) dispatch(buffer);
}
