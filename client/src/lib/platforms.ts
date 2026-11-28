// Single source of truth for every platform OnePrompt publishes to.
// Backend routes live under /access/<id>/... (see ONE_PROMPT_BACKEND/src/routes).
export type PlatformId = "linkedin" | "twitter" | "threads" | "instagram" | "reddit";

export interface Platform {
  id: PlatformId;
  name: string;
  /** Short badge text for the sidebar */
  short: string;
  color: string;
  textColor: string;
  /** Character limit of the main text/caption */
  limit: number;
  /** Value the backend writes to UserShare.platform */
  historyLabel: string;
  /** Tone hint passed to the AI generator */
  style: string;
  /** Post cannot be published without at least one image */
  requiresMedia?: boolean;
  /** Accepts image attachments at all */
  supportsMedia: boolean;
  /** Only LinkedIn accepts non-image documents */
  supportsDocuments?: boolean;
  maxMedia: number;
}

export const PLATFORMS: Platform[] = [
  {
    id: "linkedin",
    name: "LinkedIn",
    short: "Li",
    color: "bg-blue-600",
    textColor: "text-white",
    limit: 3000,
    historyLabel: "Linkedin",
    style: "Professional, business-focused, industry insights, thought leadership",
    supportsMedia: true,
    supportsDocuments: true,
    maxMedia: 10,
  },
  {
    id: "twitter",
    name: "X (Twitter)",
    short: "X",
    color: "bg-black",
    textColor: "text-white",
    limit: 280,
    historyLabel: "Twitter",
    style: "Sharp, punchy, engaging, built for virality",
    supportsMedia: true,
    maxMedia: 4,
  },
  {
    id: "threads",
    name: "Threads",
    short: "Th",
    color: "bg-zinc-800",
    textColor: "text-white",
    limit: 500,
    historyLabel: "Threads",
    style: "Casual, conversational, personable — like talking to friends",
    supportsMedia: true,
    maxMedia: 20,
  },
  {
    id: "instagram",
    name: "Instagram",
    short: "Ig",
    color: "bg-gradient-to-br from-purple-600 via-pink-500 to-orange-400",
    textColor: "text-white",
    limit: 2200,
    historyLabel: "Instagram",
    style: "Visual-first caption, emotive, emoji-friendly, hashtag block at the end",
    requiresMedia: true,
    supportsMedia: true,
    maxMedia: 10,
  },
  {
    id: "reddit",
    name: "Reddit",
    short: "R",
    color: "bg-orange-500",
    textColor: "text-white",
    limit: 40000,
    historyLabel: "Reddit",
    style: "Community-focused, conversational, authentic, no marketing speak",
    supportsMedia: false,
    maxMedia: 0,
  },
];

export const findPlatform = (id: string) => PLATFORMS.find((p) => p.id === id);

/** Connection state returned by GET /access/general/connections */
export type ConnectionState = { connected: boolean; username: string | null; expiresAt: string | null };
export type Connections = Record<PlatformId, ConnectionState>;
