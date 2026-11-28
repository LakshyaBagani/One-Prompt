import { useState, useEffect, useRef } from "react";
import { useNavigate } from "react-router-dom";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Switch } from "@/components/ui/switch";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Calendar,
  Send,
  Image as ImageIcon,
  FileText,
  Target,
  Zap,
  Sparkles,
  RefreshCw,
  Copy,
  SlidersHorizontal,
  CheckCircle2,
  AlertTriangle,
  Save,
} from "lucide-react";
import Logo from "@/components/Logo";
import api from "@/lib/api";
import { useToast } from "@/hooks/use-toast";
import { PLATFORMS, type PlatformId } from "@/lib/platforms";
import { getErrorMessage } from "@/lib/apiMessages";
import {
  rewrite,
  streamGenerate,
  AIRequestError,
  GOALS,
  LENGTHS,
  REWRITES,
  TONES,
  type AIOptions,
  type AIQuota,
  type Goal,
  type Length,
  type PlatformResult,
  type RewriteAction,
  type Tone,
  type Variant,
} from "@/lib/ai";

const platforms = PLATFORMS;

// Every draft comes from the server (POST /ai/generate, /ai/regenerate,
// /ai/rewrite). It holds the prompts and the AI key, checks each variant
// against the platform's rules and never returns one over the limit; this
// page only sends the idea and options and shows what comes back.

export default function NewPost() {
  const navigate = useNavigate();
  const { toast } = useToast();
  const [prompt, setPrompt] = useState("");
  const [selectedPlatforms, setSelectedPlatforms] = useState<string[]>([
    "linkedin",
  ]);
  const [isGenerating, setIsGenerating] = useState(false);
  const [generatedContent, setGeneratedContent] = useState<{
    [key: string]: string;
  }>({});
  const [scheduleDate, setScheduleDate] = useState("");
  const [scheduleTime, setScheduleTime] = useState("");
  const [error, setError] = useState<string>("");
  const [success, setSuccess] = useState<string>("");
  const [isPosting, setIsPosting] = useState(false);
  const [isSavingDraft, setIsSavingDraft] = useState(false);
  const [postingStatus, setPostingStatus] = useState<{
    [key: string]: "pending" | "posting" | "success" | "error";
  }>({});
  const [expandedContent, setExpandedContent] = useState<{
    [key: string]: boolean;
  }>({});
  const [redditMeta, setRedditMeta] = useState({ subreddit: "", title: "" });
  const [tone, setTone] = useState<Tone | "">("");
  const [goal, setGoal] = useState<Goal | "">("");
  const [length, setLength] = useState<Length>("standard");
  const [audience, setAudience] = useState("");
  const [useEmoji, setUseEmoji] = useState(false);
  const [linksText, setLinksText] = useState("");
  const [results, setResults] = useState<Partial<Record<PlatformId, PlatformResult>>>({});
  const [selectedVariant, setSelectedVariant] = useState<Partial<Record<PlatformId, number>>>({});
  const [platformErrors, setPlatformErrors] = useState<Partial<Record<PlatformId, string>>>({});
  const [busy, setBusy] = useState<Partial<Record<PlatformId, string>>>({});
  const [aiQuota, setAiQuota] = useState<AIQuota | null>(null);
  // While a generation streams: the text of each variant slot as it is
  // written, and the slots whose variant has already passed the gate.
  const [live, setLive] = useState<Partial<Record<PlatformId, Record<number, string>>>>({});
  const [slots, setSlots] = useState<Partial<Record<PlatformId, (Variant | undefined)[]>>>({});
  const slotsRef = useRef<Partial<Record<PlatformId, (Variant | undefined)[]>>>({});
  const selectedRef = useRef<Partial<Record<PlatformId, number>>>({});
  const [platformFiles, setPlatformFiles] = useState<{
    [platformId: string]: {
    images: File[];
    documents: File[];
    };
  }>({});

  const togglePlatform = (platformId: string) => {
    setSelectedPlatforms((prev) =>
      prev.includes(platformId)
        ? prev.filter((id) => id !== platformId)
        : [...prev, platformId]
    );
  };

  const toggleContentExpansion = (platformId: string) => {
    setExpandedContent((prev) => ({
      ...prev,
      [platformId]: !prev[platformId],
    }));
  };

  const handleFileUpload = (
    event: React.ChangeEvent<HTMLInputElement>,
    platformId: string,
    fileType: "images" | "documents"
  ) => {
    const files = Array.from(event.target.files || []);

    if (fileType === "images") {
      const imageFiles = files.filter((file) => file.type.startsWith("image/"));
      setPlatformFiles((prev) => ({
        ...prev,
        [platformId]: {
          ...prev[platformId],
          images: [...(prev[platformId]?.images || []), ...imageFiles],
          documents: prev[platformId]?.documents || [],
        },
      }));
    } else {
      const documentFiles = files.filter(
        (file) =>
          file.type === "application/pdf" ||
          file.type.includes("document") ||
          file.type.includes("text")
      );
      setPlatformFiles((prev) => ({
        ...prev,
        [platformId]: {
          ...prev[platformId],
          images: prev[platformId]?.images || [],
          documents: [...(prev[platformId]?.documents || []), ...documentFiles],
        },
      }));
    }
  };

  const removeFile = (
    platformId: string,
    fileType: "images" | "documents",
    index: number
  ) => {
    setPlatformFiles((prev) => {
      const platformFiles = prev[platformId];
      if (!platformFiles) return prev;

      return {
      ...prev,
        [platformId]: {
          ...platformFiles,
          [fileType]: platformFiles[fileType].filter((_, i) => i !== index),
        },
      };
    });
  };

  const formatFileSize = (bytes: number) => {
    if (bytes === 0) return "0 Bytes";
    const k = 1024;
    const sizes = ["Bytes", "KB", "MB", "GB"];
    const i = Math.floor(Math.log(bytes) / Math.log(k));
    return parseFloat((bytes / Math.pow(k, i)).toFixed(2)) + " " + sizes[i];
  };

  const aiOptions = (): AIOptions => {
    const imageCounts: Partial<Record<PlatformId, number>> = {};
    selectedPlatforms.forEach((id) => {
      imageCounts[id as PlatformId] = platformFiles[id]?.images?.length || 0;
    });
    return {
      idea: prompt,
      tone,
      goal,
      length,
      audience: audience.trim(),
      emoji: useEmoji,
      links: linksText
        .split(/[\s,]+/)
        .map((l) => l.trim())
        .filter(Boolean),
      imageCounts,
      documentCount: platformFiles.linkedin?.documents?.length || 0,
      subreddits: redditMeta.subreddit.trim() ? [redditMeta.subreddit.trim()] : [],
    };
  };

  // Show a variant in the editor; `index` is its position in the list shown.
  const pickVariant = (platformId: PlatformId, variant: Variant | undefined, index: number) => {
    if (!variant) return;
    selectedRef.current[platformId] = index;
    setSelectedVariant((prev) => ({ ...prev, [platformId]: index }));
    setGeneratedContent((prev) => ({ ...prev, [platformId]: variant.text }));
    if (platformId === "reddit" && variant.title) {
      setRedditMeta((m) => ({ ...m, title: variant.title || m.title }));
    }
  };

  const applyVariant = (platformId: PlatformId, result: PlatformResult, index: number) =>
    pickVariant(platformId, result.variants[index], index);

  // Stream drafts for these platforms. Each variant appears as it is
  // written; the first one that passes the server's checks goes straight
  // into the editor, and the rest follow without blocking it.
  const runStream = async (ids: PlatformId[], extra: { kind?: "regenerate"; avoidHooks?: string[] } = {}) => {
    const clear = <T,>(m: Partial<Record<PlatformId, T>>) => {
      const n = { ...m };
      ids.forEach((id) => delete n[id]);
      return n;
    };
    ids.forEach((id) => {
      slotsRef.current[id] = [undefined, undefined, undefined];
      delete selectedRef.current[id];
    });
    setSlots((s) => ({ ...s, ...Object.fromEntries(ids.map((id) => [id, [undefined, undefined, undefined]])) }));
    setLive((l) => ({ ...clear(l), ...Object.fromEntries(ids.map((id) => [id, {}])) }));
    setResults((r) => clear(r));
    setGeneratedContent((g) => {
      const n = { ...g };
      ids.forEach((id) => delete n[id]);
      return n;
    });
    setSelectedVariant((s) => clear(s));
    setPlatformErrors((e) => clear(e));
    const failed: PlatformId[] = [];
    const dropStream = (p: PlatformId) => {
      delete slotsRef.current[p];
      setSlots((s) => clear({ ...s, [p]: undefined }));
      setLive((l) => ({ ...l, [p]: {} }));
    };
    await streamGenerate(
      aiOptions(),
      ids,
      {
        delta: (p, i, text) => setLive((l) => ({ ...l, [p]: { ...(l[p] || {}), [i]: text } })),
        variant: (p, i, v) => {
          const arr = [...(slotsRef.current[p] || [])];
          arr[i] = v;
          slotsRef.current[p] = arr;
          setSlots((s) => ({ ...s, [p]: arr }));
          setLive((l) => {
            const m = { ...(l[p] || {}) };
            delete m[i];
            return { ...l, [p]: m };
          });
          if (selectedRef.current[p] === undefined) pickVariant(p, v, i);
        },
        result: (p, r) => {
          // Keep the variant the user is looking at selected in the final,
          // sorted list; fall back to the best one if it was dropped.
          const sel = selectedRef.current[p];
          const chosen = sel !== undefined ? slotsRef.current[p]?.[sel] : undefined;
          const idx = chosen ? r.variants.findIndex((x) => x.text === chosen.text) : -1;
          setResults((rs) => ({ ...rs, [p]: r }));
          dropStream(p);
          if (idx >= 0) {
            selectedRef.current[p] = idx;
            setSelectedVariant((s) => ({ ...s, [p]: idx }));
          } else {
            pickVariant(p, r.variants[0], 0);
          }
        },
        error: (p, message) => {
          failed.push(p);
          setPlatformErrors((e) => ({ ...e, [p]: message }));
          dropStream(p);
        },
        done: (quota) => {
          if (quota) setAiQuota(quota);
        },
      },
      extra
    );
    return failed;
  };

  const generateContent = async () => {
    if (!prompt.trim() || selectedPlatforms.length === 0) return;

    setIsGenerating(true);
    setError("");
    setSuccess("");
    setExpandedContent({});
    setResults({});

    try {
      const failed = await runStream(selectedPlatforms as PlatformId[]);
      if (failed.length > 0) {
        setError(`Could not draft ${failed.map((id) => platforms.find((p) => p.id === id)?.name || id).join(", ")}. Try regenerating it.`);
      }
      const ok = selectedPlatforms.length - failed.length;
      if (ok > 0) setSuccess(`Drafted ${ok} platform${ok === 1 ? "" : "s"}. Pick a variant, regenerate or rewrite it, then publish.`);
    } catch (err: unknown) {
      const detail = getErrorMessage(err, "AI request failed");
      if (err instanceof AIRequestError) {
        if (err.data?.aiQuota) setAiQuota(err.data.aiQuota as AIQuota);
        setError(`Drafting failed (${err.status}): ${detail}`);
      } else {
        setError(detail);
      }
    } finally {
      setIsGenerating(false);
    }
  };

  const regeneratePlatform = async (platformId: PlatformId) => {
    const shown = slots[platformId] ?? results[platformId]?.variants ?? [];
    const hooks = shown.map((v) => v?.hook).filter((h): h is string => !!h);
    setBusy((b) => ({ ...b, [platformId]: "regenerate" }));
    setError("");
    try {
      await runStream([platformId], { kind: "regenerate", avoidHooks: hooks });
    } catch (err: unknown) {
      setError(getErrorMessage(err, "Regenerating failed"));
    } finally {
      setBusy((b) => ({ ...b, [platformId]: undefined }));
    }
  };

  const rewritePlatform = async (platformId: PlatformId, action: RewriteAction) => {
    const text = generatedContent[platformId]?.trim();
    if (!text) return;
    setBusy((b) => ({ ...b, [platformId]: action }));
    setError("");
    try {
      const data = await rewrite(aiOptions(), platformId, action, {
        text,
        title: platformId === "reddit" ? redditMeta.title : undefined,
      });
      const label = REWRITES.find((r) => r.value === action)?.label || action;
      const added = data.result.variants.map((v) => ({ ...v, angle: `${label}: ${v.angle}` }));
      const base = results[platformId];
      const merged: PlatformResult = base
        ? { ...base, variants: [...base.variants, ...added] }
        : { ...data.result, variants: added };
      setResults((r) => ({ ...r, [platformId]: merged }));
      applyVariant(platformId, merged, merged.variants.length - added.length);
      if (data.aiQuota) setAiQuota(data.aiQuota);
    } catch (err: unknown) {
      setError(getErrorMessage(err, "Rewriting failed"));
    } finally {
      setBusy((b) => ({ ...b, [platformId]: undefined }));
    }
  };

  const copyText = (text: string, what: string) => {
    navigator.clipboard?.writeText(text);
    toast({ title: "Copied", description: `${what} copied to the clipboard.` });
  };

  // Get minimum date (today)
  const getMinDate = () => {
    const today = new Date();
    return today.toISOString().split("T")[0];
  };

  // Validate if the selected date/time is in the past
  const isDateTimeInPast = (date: string, time: string) => {
    if (!date || !time) return false;

    const selectedDateTime = new Date(`${date}T${time}`);
    const now = new Date();

    return selectedDateTime <= now;
  };

  // Get minimum time for today's date (current time + 1 minute buffer)
  const getMinTime = () => {
    const today = new Date().toISOString().split("T")[0];
    if (scheduleDate === today) {
      const now = new Date();
      // Add 1 minute buffer to current time
      now.setMinutes(now.getMinutes() + 1);
      const currentTime = now.toTimeString().slice(0, 5);
      return currentTime;
    }
    return "00:00";
  };

  // Auto-adjust time when date changes to ensure it's not in the past
  useEffect(() => {
    if (scheduleDate && scheduleTime) {
      if (isDateTimeInPast(scheduleDate, scheduleTime)) {
        const minTime = getMinTime();
        setScheduleTime(minTime);
      }
    }
  }, [scheduleDate]);

  // Route each platform to its own backend endpoint (backend: src/routes/*Route.ts).
  const publishToPlatform = async (
    platformId: string,
    content: string,
    images: File[],
    documents: File[]
  ) => {
    const multipart = (textField: string, files: File[], max: number) => {
      const fd = new FormData();
      fd.append(textField, content);
      files.slice(0, max).forEach((f) => fd.append("files", f));
      return fd;
    };
    switch (platformId) {
      case "linkedin":
        return images.length + documents.length > 0
          ? api.post("/access/linkedin/imgVideoShare", multipart("caption", [...images, ...documents], 10))
          : api.post("/access/linkedin/textShare", { text: content });
      case "twitter":
        return images.length > 0
          ? api.post("/access/twitter/shareImgWithTweet", multipart("text", images, 4))
          : api.post("/access/twitter/shareTweet", { text: content });
      case "threads":
        return api.post("/access/threads/share", multipart("text", images, 20));
      case "instagram":
        return api.post("/access/instagram/share", multipart("caption", images, 10));
      case "reddit":
        return api.post("/access/reddit/share", {
          subreddit: redditMeta.subreddit,
          title: redditMeta.title,
          text: content,
        });
      default:
        throw new Error(`Unsupported platform: ${platformId}`);
    }
  };

  // Queue a post on the backend; its scheduler publishes it at `when`.
  const schedulePost = async (
    platformId: string,
    content: string,
    images: File[],
    documents: File[],
    when: Date
  ) => {
    const platform = platforms.find((p) => p.id === platformId);
    const fd = new FormData();
    fd.append("platform", platformId);
    fd.append("text", content);
    fd.append("scheduledAt", when.toISOString());
    if (platformId === "reddit") {
      fd.append("subreddit", redditMeta.subreddit);
      fd.append("title", redditMeta.title);
    }
    const files = platformId === "linkedin" ? [...images, ...documents] : images;
    files.slice(0, platform?.maxMedia ?? 0).forEach((f) => fd.append("files", f));
    return api.post("/access/general/schedule", fd);
  };

  const validateBeforePublish = (): string | null => {
    if (selectedPlatforms.includes("instagram") && !platformFiles.instagram?.images?.length) {
      return "Instagram posts require at least one JPEG image. Attach one in the Instagram tab.";
    }
    if (selectedPlatforms.includes("reddit")) {
      if (!redditMeta.subreddit.trim()) return "Reddit posts need a subreddit. Enter one in the Reddit tab.";
      if (!redditMeta.title.trim()) return "Reddit posts need a title. Enter one in the Reddit tab.";
    }
    for (const id of selectedPlatforms) {
      const platform = platforms.find((p) => p.id === id);
      const length = generatedContent[id]?.length ?? 0;
      if (platform && length > platform.limit) {
        return `${platform.name} content exceeds the ${platform.limit.toLocaleString()} character limit. Please shorten it.`;
      }
    }
    return null;
  };

  const handleSchedulePost = async () => {
    // Validate that the selected date/time is not in the past
    if (isDateTimeInPast(scheduleDate, scheduleTime)) {
      setError(
        "Cannot schedule posts for past dates or times. Please select a future date and time."
      );
      return;
    }

    // Validate that content exists for all selected platforms
    const platformsWithoutContent = selectedPlatforms.filter(
      (platformId) => !generatedContent[platformId]?.trim()
    );

    if (platformsWithoutContent.length > 0) {
      setError(
        `Please generate content for ${platformsWithoutContent.join(", ")} before scheduling.`
      );
      return;
    }

    const validationError = validateBeforePublish();
    if (validationError) {
      setError(validationError);
      return;
    }

    // Clear any previous errors
    setError("");
    setSuccess("");
    setIsPosting(true);

    // Initialize posting status for all platforms
    const initialStatus: { [key: string]: "pending" | "posting" | "success" | "error" } = {};
    selectedPlatforms.forEach((platformId) => {
      initialStatus[platformId] = "pending";
    });
    setPostingStatus(initialStatus);

    const scheduledDateTime = new Date(`${scheduleDate}T${scheduleTime}`);
    const results: { platform: string; success: boolean; error?: string }[] = [];

    try {
      // Make separate API call for each selected platform using platform-specific endpoints
      for (const platformId of selectedPlatforms) {
        const platform = platforms.find((p) => p.id === platformId);
        if (!platform) continue;

        const content = generatedContent[platformId];
        if (!content?.trim()) continue;

        // Update status to posting
        setPostingStatus((prev) => ({
          ...prev,
          [platformId]: "posting",
        }));

        try {
          // Get platform-specific files
          const platformFilesData = platformFiles[platformId];
          const platformImages = platformFilesData?.images || [];
          const platformDocuments = platformFilesData?.documents || [];
          const response = await schedulePost(platformId, content, platformImages, platformDocuments, scheduledDateTime);

          if (response.data?.success) {
            setPostingStatus((prev) => ({
              ...prev,
              [platformId]: "success",
            }));
            results.push({ platform: platform.name, success: true });
          } else {
            const errorMsg = response.data?.message;
            throw new Error(
              typeof errorMsg === 'string' 
                ? errorMsg 
                : errorMsg 
                  ? String(errorMsg) 
                  : "Failed to schedule post"
            );
          }
        } catch (err: any) {
          // Safely extract error message, ensuring it's always a string
          let errorMessage = "Failed to schedule post";
          if (err?.response?.data?.message) {
            errorMessage = typeof err.response.data.message === 'string' 
              ? err.response.data.message 
              : String(err.response.data.message);
          } else if (err?.message) {
            errorMessage = typeof err.message === 'string' 
              ? err.message 
              : String(err.message);
          } else if (err) {
            errorMessage = typeof err === 'string' ? err : String(err);
          }
          
          setPostingStatus((prev) => ({
            ...prev,
            [platformId]: "error",
          }));
          results.push({
            platform: platform.name,
            success: false,
            error: errorMessage,
          });
        }

        // Small delay between API calls
        if (selectedPlatforms.indexOf(platformId) < selectedPlatforms.length - 1) {
          await new Promise((resolve) => setTimeout(resolve, 500));
        }
      }

      // Show results
      const successCount = results.filter((r) => r.success).length;
      const errorCount = results.filter((r) => !r.success).length;

      if (successCount > 0) {
        toast({
          title: "Posts Scheduled",
          description: `Successfully scheduled ${successCount} post${successCount > 1 ? "s" : ""} for ${scheduleDate} at ${scheduleTime}`,
        });
      }

      if (errorCount > 0) {
        const errorPlatforms = results
          .filter((r) => !r.success)
          .map((r) => (r.error ? `${r.platform} (${r.error})` : r.platform))
          .join("; ");
        setError(`Failed to schedule posts for ${errorPlatforms}`);
      }

      // Navigate to history if all successful
      if (errorCount === 0 && successCount === selectedPlatforms.length) {
        // Update post count after all platforms have successfully posted
        try {
          await api.post('/access/general/updatePostCount');
          console.log('Post count updated');
        } catch (updateError) {
          console.error('Error updating post count:', updateError);
          // Don't block navigation if post count update fails
        }
        
        setTimeout(() => {
          navigate("/dashboard/history");
        }, 2000);
      }
    } catch (err) {
      console.error("Error scheduling posts:", err);
      setError("An unexpected error occurred while scheduling posts.");
    } finally {
      setIsPosting(false);
    }
  };

  // Keep the posts as drafts on the server. No connected account is needed,
  // and they show in Post History. Attachments are not saved with a draft.
  const handleSaveDraft = async () => {
    const ids = selectedPlatforms.filter(
      (id) => generatedContent[id]?.trim() || (id === "reddit" && redditMeta.title.trim())
    );
    if (ids.length === 0) {
      setError("Generate or write a post before saving a draft.");
      return;
    }
    setError("");
    setSuccess("");
    setIsSavingDraft(true);
    const failed: string[] = [];
    for (const id of ids) {
      const name = platforms.find((p) => p.id === id)?.name ?? id;
      try {
        await api.post("/access/general/drafts", {
          platform: id,
          text: generatedContent[id] ?? "",
          ...(id === "reddit" ? { title: redditMeta.title, subreddit: redditMeta.subreddit } : {}),
        });
      } catch (err) {
        failed.push(`${name}: ${getErrorMessage(err, "could not save the draft")}`);
      }
    }
    setIsSavingDraft(false);
    const saved = ids.length - failed.length;
    if (saved > 0) {
      setSuccess(`Saved ${saved} draft${saved === 1 ? "" : "s"}. Find ${saved === 1 ? "it" : "them"} in Post History.`);
      toast({ title: "Draft saved", description: `Saved ${saved} draft${saved === 1 ? "" : "s"} to Post History.` });
    }
    if (failed.length > 0) setError(`Could not save drafts for ${failed.join("; ")}`);
  };

  const handlePostNow = async () => {
    // Validate that content exists for all selected platforms
    const platformsWithoutContent = selectedPlatforms.filter(
      (platformId) => !generatedContent[platformId]?.trim()
    );

    if (platformsWithoutContent.length > 0) {
      setError(
        `Please generate content for ${platformsWithoutContent.join(", ")} before posting.`
      );
      return;
    }

    const validationError = validateBeforePublish();
    if (validationError) {
      setError(validationError);
      return;
    }

    // Clear any previous errors
    setError("");
    setSuccess("");
    setIsPosting(true);

    // Initialize posting status for all platforms
    const initialStatus: { [key: string]: "pending" | "posting" | "success" | "error" } = {};
    selectedPlatforms.forEach((platformId) => {
      initialStatus[platformId] = "pending";
    });
    setPostingStatus(initialStatus);

    const results: { platform: string; success: boolean; error?: string }[] = [];

    try {
      // Make separate API call for each selected platform using platform-specific endpoints
      for (const platformId of selectedPlatforms) {
        const platform = platforms.find((p) => p.id === platformId);
        if (!platform) continue;

        const content = generatedContent[platformId];
        if (!content?.trim()) continue;

        // Update status to posting
        setPostingStatus((prev) => ({
          ...prev,
          [platformId]: "posting",
        }));

        try {
          // Get platform-specific files
          const platformFilesData = platformFiles[platformId];
          const platformImages = platformFilesData?.images || [];
          const platformDocuments = platformFilesData?.documents || [];
          const response = await publishToPlatform(platformId, content, platformImages, platformDocuments);

          if (response.data?.success) {
            setPostingStatus((prev) => ({
              ...prev,
              [platformId]: "success",
            }));
            results.push({ platform: platform.name, success: true });
          } else {
            const errorMsg = response.data?.message;
            throw new Error(
              typeof errorMsg === 'string' 
                ? errorMsg 
                : errorMsg 
                  ? String(errorMsg) 
                  : "Failed to post"
            );
          }
        } catch (err: any) {
          // Safely extract error message, ensuring it's always a string
          let errorMessage = "Failed to post";
          if (err?.response?.data?.message) {
            errorMessage = typeof err.response.data.message === 'string' 
              ? err.response.data.message 
              : String(err.response.data.message);
          } else if (err?.message) {
            errorMessage = typeof err.message === 'string' 
              ? err.message 
              : String(err.message);
          } else if (err) {
            errorMessage = typeof err === 'string' ? err : String(err);
          }
          
          setPostingStatus((prev) => ({
            ...prev,
            [platformId]: "error",
          }));
          results.push({
            platform: platform.name,
            success: false,
            error: errorMessage,
          });
        }

        // Small delay between API calls
        if (selectedPlatforms.indexOf(platformId) < selectedPlatforms.length - 1) {
          await new Promise((resolve) => setTimeout(resolve, 500));
        }
      }

      // Show results
      const successCount = results.filter((r) => r.success).length;
      const errorCount = results.filter((r) => !r.success).length;

      if (successCount > 0) {
        toast({
          title: "Posts Published",
          description: `Successfully posted to ${successCount} platform${successCount > 1 ? "s" : ""}`,
        });
      }

      if (errorCount > 0) {
        const errorPlatforms = results
          .filter((r) => !r.success)
          .map((r) => (r.error ? `${r.platform} (${r.error})` : r.platform))
          .join("; ");
        setError(`Failed to post to ${errorPlatforms}`);
      }

      // Navigate to history if all successful
      if (errorCount === 0 && successCount === selectedPlatforms.length) {
        // Update post count after all platforms have successfully posted
        try {
          await api.post('/access/general/updatePostCount');
        } catch (updateError) {
          console.error('Error updating post count:', updateError);
          // Don't block navigation if post count update fails
        }
        
        setTimeout(() => {
          navigate("/dashboard/history");
        }, 2000);
      }
    } catch (err) {
      console.error("Error posting:", err);
      setError("An unexpected error occurred while posting.");
    } finally {
      setIsPosting(false);
    }
  };

  return (
    <div className="max-w-6xl mx-auto space-y-8 animate-fade-in">
      {/* Header */}
      <div className="text-center space-y-4">
        <div className="flex items-center justify-center gap-4 mb-4">
          <Logo size="xl" />
          <h1 className="text-4xl font-bold bg-gradient-primary bg-clip-text text-transparent">
            Create Your Next Viral Post
          </h1>
        </div>
        <p className="text-xl text-muted-foreground max-w-2xl mx-auto">
          Start with a single prompt and watch AI craft perfect content for each
          platform
        </p>
      </div>

      {/* Main Content */}
      <div className="grid lg:grid-cols-2 gap-8">
        {/* Left Column - Input */}
        <div className="space-y-6">
          <Card className="bg-gradient-glass backdrop-blur-glass border-glass-border">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Sparkles className="w-5 h-5 text-primary" />
                Start With Your Prompt
              </CardTitle>
              <CardDescription>
                Describe your idea, share a thought, or upload media to get
                started
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div>
                <Label htmlFor="prompt">Your Content Idea</Label>
                <Textarea
                  id="prompt"
                  placeholder="E.g., 'Share insights about the future of AI in content creation' or 'Announce our new product launch'"
                  value={prompt}
                  onChange={(e) => setPrompt(e.target.value)}
                  className="min-h-[120px] mt-2 bg-background/50 resize-none overflow-hidden"
                  style={{
                    height: prompt
                      ? `${Math.max(
                          120,
                          Math.min(400, prompt.split("\n").length * 24 + 80)
                        )}px`
                      : "120px",
                  }}
                />
                <div className="flex justify-between items-center mt-2 text-sm text-muted-foreground">
                  <span>
                    Describe your content idea in detail for better AI
                    generation
                  </span>
                  <span>{prompt.length} characters</span>
                </div>
              </div>

            </CardContent>
          </Card>

          <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <SlidersHorizontal className="w-5 h-5 text-primary" />
                Tone & Goal
              </CardTitle>
              <CardDescription>
                Optional. The AI writes from your idea only and never adds facts you did not give.
              </CardDescription>
            </CardHeader>
            <CardContent className="grid grid-cols-2 gap-4">
              <div>
                <Label>Tone</Label>
                <Select value={tone || "auto"} onValueChange={(v) => setTone(v === "auto" ? "" : (v as Tone))}>
                  <SelectTrigger className="mt-1 bg-background/50" data-testid="tone-select">
                    <SelectValue placeholder="Match my notes" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">Match my notes</SelectItem>
                    {TONES.map((t) => (
                      <SelectItem key={t.value} value={t.value}>{t.label}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <Label>Goal</Label>
                <Select value={goal || "none"} onValueChange={(v) => setGoal(v === "none" ? "" : (v as Goal))}>
                  <SelectTrigger className="mt-1 bg-background/50" data-testid="goal-select">
                    <SelectValue placeholder="Any" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="none">Any</SelectItem>
                    {GOALS.map((g) => (
                      <SelectItem key={g.value} value={g.value}>{g.label}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <Label>Length</Label>
                <Select value={length} onValueChange={(v) => setLength(v as Length)}>
                  <SelectTrigger className="mt-1 bg-background/50" data-testid="length-select">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {LENGTHS.map((l) => (
                      <SelectItem key={l.value} value={l.value}>{l.label}</SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div>
                <Label htmlFor="audience">Audience</Label>
                <Input
                  id="audience"
                  placeholder="e.g. backend engineers"
                  value={audience}
                  maxLength={200}
                  onChange={(e) => setAudience(e.target.value)}
                  className="mt-1 bg-background/50"
                />
              </div>
              <div className="col-span-2">
                <Label htmlFor="links">Links to share</Label>
                <Input
                  id="links"
                  placeholder="https://… (LinkedIn puts links in the first comment)"
                  value={linksText}
                  onChange={(e) => setLinksText(e.target.value)}
                  className="mt-1 bg-background/50"
                />
              </div>
              <div className="col-span-2 flex items-center justify-between">
                <Label htmlFor="emoji">Allow a few emoji</Label>
                <Switch id="emoji" checked={useEmoji} onCheckedChange={setUseEmoji} />
              </div>
            </CardContent>
          </Card>

          <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <Target className="w-5 h-5 text-primary" />
                Select Platforms
              </CardTitle>
              <CardDescription>
                Choose where you want to publish this content
              </CardDescription>
            </CardHeader>
            <CardContent>
              <div className="grid gap-3">
                {platforms.map((platform) => (
                  <div
                    key={platform.id}
                    className="flex items-center justify-between p-3 rounded-lg border border-border/50 hover:bg-muted/30 transition-colors"
                  >
                    <div className="flex items-center gap-3">
                      <div
                        className={`w-8 h-8 ${platform.color} rounded flex items-center justify-center`}
                      >
                        <span
                          className={`text-xs font-bold ${platform.textColor}`}
                        >
                          {platform.name.charAt(0)}
                        </span>
                      </div>
                      <div>
                        <p className="font-medium">{platform.name}</p>
                        <p className="text-sm text-muted-foreground">
                          {platform.limit.toLocaleString()} character limit
                        </p>
                      </div>
                    </div>
                    <Switch
                      checked={selectedPlatforms.includes(platform.id)}
                      onCheckedChange={() => togglePlatform(platform.id)}
                    />
                  </div>
                ))}
              </div>
            </CardContent>
          </Card>

          {error && (
            <div className="p-3 bg-destructive/10 border border-destructive/20 rounded-lg">
              <p className="text-sm text-destructive">{error}</p>
              <div className="mt-3 flex gap-2">
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => setError("")}
                  className="text-xs"
                >
                  Dismiss
                </Button>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={generateContent}
                  disabled={isGenerating}
                  className="text-xs"
                >
                  {isGenerating ? "Retrying..." : "Retry"}
                </Button>
              </div>
            </div>
          )}

          {success && (
            <div className="p-3 bg-green-500/10 border border-green-500/20 rounded-lg">
              <p className="text-sm text-green-600">{success}</p>
            </div>
          )}

          {aiQuota && aiQuota.limit !== null && (
            <p className="text-xs text-muted-foreground" data-testid="ai-quota">
              AI drafts today: {aiQuota.used} of {aiQuota.limit} ({aiQuota.plan} plan)
            </p>
          )}

          {isGenerating && (
            <div className="p-3 bg-blue-500/10 border border-blue-500/20 rounded-lg">
              <p className="text-sm text-blue-600 flex items-center gap-2">
                <Zap className="w-4 h-4 animate-pulse" />
                Generating content...
              </p>
              <div className="mt-2 space-y-2">
                {selectedPlatforms.map((platformId, index) => {
                  const platform = platforms.find((p) => p.id === platformId);
                  return (
                    <div
                      key={platformId}
                      className="flex items-center gap-2 text-xs"
                    >
                      <div className="w-2 h-2 bg-blue-500 rounded-full animate-pulse"></div>
                      <span>Generating {platform?.name} content...</span>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {selectedPlatforms.length === 0 && (
            <div className="p-3 bg-amber-500/10 border border-amber-500/20 rounded-lg">
              <p className="text-sm text-amber-600">
                Please select at least one platform to generate content for.
              </p>
            </div>
          )}

          

          <Button
            data-testid="generate-button"
            onClick={generateContent}
            disabled={
              !prompt.trim() || selectedPlatforms.length === 0 || isGenerating
            }
            className="w-full bg-gradient-primary hover:shadow-glow transition-all duration-300"
            size="lg"
          >
            {isGenerating ? (
              <>
                <Zap className="w-5 h-5 mr-2 animate-spin" />
                Generating {selectedPlatforms.length} platform-specific posts...
              </>
            ) : (
              <>
                <Sparkles className="w-5 h-5 mr-2" />
                Generate {selectedPlatforms.length} platform-specific posts
              </>
            )}
          </Button>
        </div>

        {/* Right Column - Preview */}
        <div className="space-y-6">
          <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
            <CardHeader>
              <CardTitle>Content Preview</CardTitle>
              <CardDescription>
                See how your content will look on each platform
              </CardDescription>
            </CardHeader>
            <CardContent>
              {Object.keys(generatedContent).length > 0 || Object.keys(slots).length > 0 || Object.keys(results).length > 0 ? (
                <Tabs defaultValue={selectedPlatforms[0]} className="w-full">
                  <TabsList className="grid w-full" style={{ gridTemplateColumns: `repeat(${selectedPlatforms.length}, minmax(0, 1fr))` }}>
                    {selectedPlatforms.map((platformId) => {
                      const platform = platforms.find(
                        (p) => p.id === platformId
                      );
                      return (
                        <TabsTrigger key={platformId} value={platformId}>
                          {platform?.name}
                        </TabsTrigger>
                      );
                    })}
                  </TabsList>
                  {selectedPlatforms.map((platformId) => {
                    const platform = platforms.find((p) => p.id === platformId);
                    const content = generatedContent[platformId];
                    return (
                      <TabsContent
                        key={platformId}
                        value={platformId}
                        className="mt-4"
                      >
                        <div className="space-y-4">
                          <div className="flex items-center gap-2">
                            <div
                              className={`w-6 h-6 ${platform?.color} rounded flex items-center justify-center`}
                            >
                              <span
                                className={`text-xs font-bold ${platform?.textColor}`}
                              >
                                {platform?.name.charAt(0)}
                              </span>
                            </div>
                            <span className="font-medium">
                              {platform?.name}
                            </span>
                            <Badge
                              variant={
                                content &&
                                content.length > (platform?.limit || 0)
                                  ? "destructive"
                                  : "secondary"
                              }
                              className="ml-auto font-mono text-xs"
                            >
                              {content?.length || 0}/
                              {platform?.limit?.toLocaleString()}
                            </Badge>
                          </div>

                          {content && (
                            <div className="flex items-center justify-between text-xs text-muted-foreground mb-2">
                              <span>Character count: {content.length}</span>
                              <span
                                className={
                                  content.length > (platform?.limit || 0)
                                    ? "text-destructive"
                                    : "text-green-600"
                                }
                              >
                                {content.length > (platform?.limit || 0)
                                  ? "⚠️ Exceeds limit"
                                  : "✅ Within limit"}
                              </span>
                            </div>
                          )}

                          {(() => {
                            const result = results[platformId as PlatformId];
                            const sel = selectedVariant[platformId as PlatformId] ?? 0;
                            const working = busy[platformId as PlatformId];
                            const streaming = slots[platformId as PlatformId];
                            const shown: (Variant | undefined)[] = streaming ?? result?.variants ?? [];
                            const liveText = live[platformId as PlatformId] || {};
                            const variant: Variant | undefined = shown[sel];
                            return (
                              <div className="space-y-3">
                                {platformErrors[platformId as PlatformId] && (
                                  <p className="text-xs text-destructive">{platformErrors[platformId as PlatformId]}</p>
                                )}
                                {shown.length > 0 && (
                                  <div className="grid gap-2 sm:grid-cols-3" data-testid={`variants-${platformId}`}>
                                    {shown.map((v, i) =>
                                      v ? (
                                        <button
                                          key={`${platformId}-variant-${i}`}
                                          type="button"
                                          data-testid={`variant-${platformId}-${i}`}
                                          onClick={() => pickVariant(platformId as PlatformId, v, i)}
                                          className={`text-left p-2 rounded-lg border transition-colors ${
                                            i === sel && selectedVariant[platformId as PlatformId] !== undefined ? "border-primary bg-primary/10" : "border-border/50 hover:bg-muted/30"
                                          }`}
                                          title={v.why}
                                        >
                                          <p className="text-xs font-medium line-clamp-1">
                                            {i + 1}. {v.angle || "Variant"}
                                          </p>
                                          <p className="text-[11px] text-muted-foreground line-clamp-2 mt-0.5">{v.why}</p>
                                          <div className="flex items-center gap-1 mt-1 text-[11px]">
                                            {v.checks.passed ? (
                                              <span className="flex items-center gap-1 text-green-600">
                                                <CheckCircle2 className="w-3 h-3" /> Checks passed
                                              </span>
                                            ) : (
                                              <span className="flex items-center gap-1 text-amber-600">
                                                <AlertTriangle className="w-3 h-3" /> Review
                                              </span>
                                            )}
                                            <span className="ml-auto font-mono text-muted-foreground">{v.charCount}</span>
                                          </div>
                                        </button>
                                      ) : (
                                        <div
                                          key={`${platformId}-writing-${i}`}
                                          data-testid={`writing-${platformId}-${i}`}
                                          className="p-2 rounded-lg border border-dashed border-border/50"
                                        >
                                          <p className="text-xs font-medium flex items-center gap-1 text-blue-600">
                                            <Zap className="w-3 h-3 animate-pulse" />
                                            {liveText[i] ? `Writing variant ${i + 1}...` : `Starting variant ${i + 1}...`}
                                          </p>
                                          <p className="text-[11px] text-muted-foreground line-clamp-3 mt-0.5 whitespace-pre-wrap">
                                            {liveText[i] || ""}
                                          </p>
                                        </div>
                                      )
                                    )}
                                  </div>
                                )}
                                {!generatedContent[platformId] && Object.values(liveText).some(Boolean) && (
                                  <div
                                    data-testid={`live-${platformId}`}
                                    className="p-3 rounded-md border border-border/50 bg-background/50 text-sm whitespace-pre-wrap min-h-[120px]"
                                  >
                                    {liveText[Math.min(...Object.keys(liveText).filter((k) => liveText[Number(k)]).map(Number))]}
                                    <span className="inline-block w-1.5 h-4 ml-0.5 align-middle bg-primary animate-pulse" />
                                  </div>
                                )}
                                {(result || streaming) && (
                                  <div className="flex flex-wrap gap-2">
                                    <Button
                                      variant="outline"
                                      size="sm"
                                      data-testid={`regenerate-${platformId}`}
                                      disabled={!!working || isGenerating || !!streaming}
                                      onClick={() => regeneratePlatform(platformId as PlatformId)}
                                    >
                                      <RefreshCw className={`w-3 h-3 mr-1 ${working === "regenerate" ? "animate-spin" : ""}`} />
                                      {working === "regenerate" ? "Regenerating..." : "Regenerate"}
                                    </Button>
                                    {REWRITES.map((r) => (
                                      <Button
                                        key={r.value}
                                        variant="outline"
                                        size="sm"
                                        data-testid={`rewrite-${platformId}-${r.value}`}
                                        disabled={!!working || isGenerating || !!streaming || !generatedContent[platformId]?.trim()}
                                        onClick={() => rewritePlatform(platformId as PlatformId, r.value)}
                                      >
                                        {working === r.value ? "Rewriting..." : r.label}
                                      </Button>
                                    ))}
                                  </div>
                                )}
                                {result && result.warnings.length > 0 && (
                                  <div className="p-2 bg-amber-500/10 border border-amber-500/20 rounded text-xs text-amber-600 space-y-1">
                                    {result.warnings.map((w) => (
                                      <p key={w}>{w}</p>
                                    ))}
                                  </div>
                                )}
                                {variant && !variant.checks.passed && (
                                  <ul className="text-xs text-amber-600 list-disc list-inside space-y-0.5">
                                    {variant.checks.problems
                                      .filter((p) => p.severity === "error")
                                      .slice(0, 3)
                                      .map((p) => (
                                        <li key={p.code + p.message}>{p.message}</li>
                                      ))}
                                  </ul>
                                )}
                              </div>
                            );
                          })()}

                          {platformId === "reddit" && (
                            <div className="grid grid-cols-2 gap-3">
                              <div>
                                <Label htmlFor="reddit-subreddit" className="text-xs">
                                  Subreddit
                                </Label>
                                <Input
                                  id="reddit-subreddit"
                                  placeholder="r/yoursubreddit"
                                  value={redditMeta.subreddit}
                                  onChange={(e) =>
                                    setRedditMeta((m) => ({ ...m, subreddit: e.target.value }))
                                  }
                                  className="mt-1 bg-background/50"
                                />
                              </div>
                              <div>
                                <Label htmlFor="reddit-title" className="text-xs">
                                  Title ({redditMeta.title.length}/300)
                                </Label>
                                <Input
                                  id="reddit-title"
                                  placeholder="Post title"
                                  maxLength={300}
                                  value={redditMeta.title}
                                  onChange={(e) =>
                                    setRedditMeta((m) => ({ ...m, title: e.target.value }))
                                  }
                                  className="mt-1 bg-background/50"
                                />
                              </div>
                            </div>
                          )}
                          {platformId === "instagram" && (
                            <p className="text-xs text-muted-foreground">
                              Instagram requires at least one JPEG image. The text below is the caption.
                            </p>
                          )}

                          <div className="relative">
                            <Textarea
                              value={content || ""}
                              onChange={(e) =>
                                setGeneratedContent((prev) => ({
                                  ...prev,
                                  [platformId]: e.target.value,
                                }))
                              }
                              className={`bg-background/50 resize-none transition-all duration-300 ${
                                expandedContent[platformId]
                                  ? "min-h-[400px]"
                                  : "min-h-[200px]"
                              }`}
                              placeholder="Generated content will appear here..."
                              style={{
                                height: expandedContent[platformId]
                                  ? "400px"
                                  : content
                                  ? `${Math.max(
                                      200,
                                      Math.min(
                                        300,
                                        content.split("\n").length * 24 + 100
                                      )
                                    )}px`
                                  : "200px",
                              }}
                            />

                            {content && (
                              <div className="absolute top-2 right-2 flex gap-1">
                                <Button
                                  variant="outline"
                                  size="sm"
                                  onClick={() => copyText(content, "Post")}
                                  className="h-6 w-6 p-0 bg-background/80 hover:bg-background text-xs"
                                  title="Copy to clipboard"
                                >
                                  <Copy className="w-3 h-3" />
                                </Button>
                                <Button
                                  variant="outline"
                                  size="sm"
                                  onClick={() =>
                                    toggleContentExpansion(platformId)
                                  }
                                  className="h-6 w-6 p-0 bg-background/80 hover:bg-background"
                                  title={
                                    expandedContent[platformId]
                                      ? "Collapse"
                                      : "Expand"
                                  }
                                >
                                  {expandedContent[platformId] ? "−" : "+"}
                                </Button>
                              </div>
                            )}
                          </div>
                          {content &&
                            content.length > (platform?.limit || 0) && (
                              <div className="flex items-center gap-2 text-destructive text-sm bg-destructive/10 p-2 rounded border border-destructive/20">
                                <span>⚠️</span>
                                <span>
                                  Content exceeds {platform?.name} limit by{" "}
                                  {content.length - (platform?.limit || 0)}{" "}
                                  characters. Consider editing to fit within{" "}
                                  {platform?.limit?.toLocaleString()}{" "}
                                  characters.
                                </span>
                              </div>
                            )}

                          {(() => {
                            const shown = slots[platformId as PlatformId] ?? results[platformId as PlatformId]?.variants ?? [];
                            const variant = shown[selectedVariant[platformId as PlatformId] ?? 0];
                            if (!variant || selectedVariant[platformId as PlatformId] === undefined) return null;
                            return (
                              <div className="space-y-3">
                                {variant.firstComment && (
                                  <div className="p-2 rounded border border-border/50 bg-muted/20" data-testid={`first-comment-${platformId}`}>
                                    <div className="flex items-center justify-between">
                                      <Label className="text-xs">
                                        First comment {platformId === "linkedin" ? "(links go here so LinkedIn shows the post to more people)" : "(hashtags)"}
                                      </Label>
                                      <Button variant="ghost" size="sm" className="h-6 px-2" onClick={() => copyText(variant.firstComment, "First comment")}>
                                        <Copy className="w-3 h-3" />
                                      </Button>
                                    </div>
                                    <p className="text-xs whitespace-pre-wrap mt-1">{variant.firstComment}</p>
                                  </div>
                                )}
                                {variant.thread && variant.thread.length > 0 && (
                                  <div className="p-2 rounded border border-border/50 bg-muted/20">
                                    <div className="flex items-center justify-between">
                                      <Label className="text-xs">
                                        {platformId === "twitter" ? "Thread option" : "Follow-up posts"} ({variant.thread.length})
                                      </Label>
                                      <Button variant="ghost" size="sm" className="h-6 px-2" onClick={() => copyText(variant.thread!.join("\n\n"), "Thread")}>
                                        <Copy className="w-3 h-3" />
                                      </Button>
                                    </div>
                                    <div className="space-y-1 mt-1">
                                      {variant.thread.map((t, i) => (
                                        <p key={i} className="text-xs whitespace-pre-wrap border-l-2 border-border pl-2">{t}</p>
                                      ))}
                                    </div>
                                  </div>
                                )}
                                {variant.altText && (
                                  <div className="p-2 rounded border border-border/50 bg-muted/20">
                                    <Label className="text-xs">Suggested alt text (check it matches your image)</Label>
                                    <p className="text-xs mt-1">{variant.altText}</p>
                                  </div>
                                )}
                                {variant.subreddits && variant.subreddits.length > 0 && (
                                  <div className="space-y-1">
                                    <Label className="text-xs">Subreddits (suggestions: check each community's rules)</Label>
                                    <div className="flex flex-wrap gap-2">
                                      {variant.subreddits.map((s) => (
                                        <button
                                          key={s.name}
                                          type="button"
                                          title={s.reason}
                                          onClick={() => setRedditMeta((m) => ({ ...m, subreddit: s.name }))}
                                          className="text-xs px-2 py-1 rounded-full border border-border/50 hover:bg-muted/30"
                                        >
                                          r/{s.name} {s.fromNotes ? "· yours" : "· suggested"}
                                        </button>
                                      ))}
                                    </div>
                                  </div>
                                )}
                              </div>
                            );
                          })()}

                          {/* Platform-Specific File Upload */}
                          {platform?.supportsMedia && (
                          <div className="space-y-3 border-t border-border/50 pt-4">
                            <div className="flex items-center justify-between">
                              <Label className="text-sm font-medium">
                                Attach Files for {platform?.name}
                              </Label>
                            </div>

                            <div className="flex gap-2">
                              <Button
                                variant="outline"
                                size="sm"
                                className="flex-1"
                                asChild
                              >
                                <label
                                  htmlFor={`image-upload-${platformId}`}
                                  className="cursor-pointer"
                                >
                                  <ImageIcon className="w-4 h-4 mr-2" />
                                  Add Image
                                  <input
                                    id={`image-upload-${platformId}`}
                                    type="file"
                                    multiple
                                    accept="image/*"
                                    onChange={(e) =>
                                      handleFileUpload(e, platformId, "images")
                                    }
                                    className="hidden"
                                  />
                                </label>
                              </Button>
                              {platform?.supportsDocuments && (
                              <Button
                                variant="outline"
                                size="sm"
                                className="flex-1"
                                asChild
                              >
                                <label
                                  htmlFor={`document-upload-${platformId}`}
                                  className="cursor-pointer"
                                >
                                  <FileText className="w-4 h-4 mr-2" />
                                  Add Document
                                  <input
                                    id={`document-upload-${platformId}`}
                                    type="file"
                                    multiple
                                    accept=".pdf,.doc,.docx,.txt,.rtf"
                                    onChange={(e) =>
                                      handleFileUpload(
                                        e,
                                        platformId,
                                        "documents"
                                      )
                                    }
                                    className="hidden"
                                  />
                                </label>
                              </Button>
                              )}
                            </div>

                            {/* Display Platform-Specific Files */}
                            {(() => {
                              const platformFilesData =
                                platformFiles[platformId];
                              const platformImages =
                                platformFilesData?.images || [];
                              const platformDocuments =
                                platformFilesData?.documents || [];

                              if (
                                platformImages.length === 0 &&
                                platformDocuments.length === 0
                              ) {
                                return null;
                              }

                              return (
                                <div className="space-y-3">
                                  {/* Images */}
                                  {platformImages.length > 0 && (
                                    <div className="space-y-2">
                                      <div className="flex items-center gap-2">
                                        <ImageIcon className="w-4 h-4 text-blue-500" />
                                        <span className="text-sm font-medium text-blue-600">
                                          Images ({platformImages.length})
                                        </span>
                                      </div>
                                      <div className="grid grid-cols-2 sm:grid-cols-3 gap-2">
                                        {platformImages.map((file, index) => (
                                          <div
                                            key={`${platformId}-image-${index}`}
                                            className="relative group"
                                          >
                                            <div className="aspect-square bg-muted/30 rounded-lg border border-border/50 flex items-center justify-center overflow-hidden">
                                              <img
                                                src={URL.createObjectURL(file)}
                                                alt={`${platform?.name} image ${index + 1}`}
                                                className="w-full h-full object-cover"
                                              />
                                            </div>
                                            <Button
                                              variant="destructive"
                                              size="sm"
                                              className="absolute -top-2 -right-2 h-6 w-6 p-0 rounded-full opacity-0 group-hover:opacity-100 transition-opacity"
                                              onClick={() =>
                                                removeFile(
                                                  platformId,
                                                  "images",
                                                  index
                                                )
                                              }
                                              title="Remove image"
                                            >
                                              ×
                                            </Button>
                                            <p className="text-xs text-muted-foreground mt-1 truncate">
                                              {file.name}
                                            </p>
                                          </div>
                                        ))}
                                      </div>
                                    </div>
                                  )}

                                  {/* Documents */}
                                  {platformDocuments.length > 0 && (
                                    <div className="space-y-2">
                                      <div className="flex items-center gap-2">
                                        <FileText className="w-4 h-4 text-green-500" />
                                        <span className="text-sm font-medium text-green-600">
                                          Documents ({platformDocuments.length})
                                        </span>
                                      </div>
                                      <div className="space-y-2">
                                        {platformDocuments.map(
                                          (file, index) => (
                                            <div
                                              key={`${platformId}-document-${index}`}
                                              className="flex items-center justify-between p-3 bg-muted/30 rounded-lg border border-border/50"
                                            >
                                              <div className="flex items-center gap-3">
                                                <FileText className="w-5 h-5 text-green-500" />
                                                <div>
                                                  <p className="text-sm font-medium">
                                                    {file.name}
                                                  </p>
                                                  <p className="text-xs text-muted-foreground">
                                                    {formatFileSize(file.size)}
                                                  </p>
                                                </div>
                                              </div>
                                              <Button
                                                variant="ghost"
                                                size="sm"
                                                className="h-6 w-6 p-0 text-destructive hover:text-destructive"
                                                onClick={() =>
                                                  removeFile(
                                                    platformId,
                                                    "documents",
                                                    index
                                                  )
                                                }
                                                title="Remove document"
                                              >
                                                ×
                                              </Button>
                                            </div>
                                          )
                                        )}
                                      </div>
                                    </div>
                                  )}
                                </div>
                              );
                            })()}
                          </div>
                          )}
                        </div>
                      </TabsContent>
                    );
                  })}
                </Tabs>
              ) : (
                <div className="text-center py-12 text-muted-foreground">
                  <Sparkles className="w-12 h-12 mx-auto mb-4 opacity-50" />
                  <p>Generate content to see platform-specific previews</p>
                </div>
              )}
            </CardContent>
          </Card>

          {Object.keys(generatedContent).length > 0 && (
            <Card className="bg-gradient-glass backdrop-blur-glass border-glass-border">
              <CardHeader>
                <CardTitle className="flex items-center gap-2">
                  <Calendar className="w-5 h-5 text-primary" />
                  Schedule & Publish
                </CardTitle>
              </CardHeader>
              <CardContent className="space-y-4">
                <div className="grid grid-cols-2 gap-4">
                  <div>
                    <Label htmlFor="date">Date</Label>
                    <Input
                      id="date"
                      type="date"
                      value={scheduleDate}
                      onChange={(e) => setScheduleDate(e.target.value)}
                      min={getMinDate()}
                      className="mt-1"
                    />
                  </div>
                  <div>
                    <Label htmlFor="time">Time</Label>
                    <Input
                      id="time"
                      type="time"
                      value={scheduleTime}
                      onChange={(e) => setScheduleTime(e.target.value)}
                      min={getMinTime()}
                      className="mt-1"
                    />
                  </div>
                </div>

                {/* Posting Status Display */}
                {isPosting && (
                  <div className="space-y-2 p-3 bg-blue-500/10 border border-blue-500/20 rounded-lg">
                    <p className="text-sm font-medium text-blue-600">
                      Posting to platforms...
                    </p>
                    <div className="space-y-1">
                      {selectedPlatforms.map((platformId) => {
                        const platform = platforms.find((p) => p.id === platformId);
                        const status = postingStatus[platformId];
                        return (
                          <div
                            key={platformId}
                            className="flex items-center gap-2 text-xs"
                          >
                            <div
                              className={`w-2 h-2 rounded-full ${
                                status === "success"
                                  ? "bg-green-500"
                                  : status === "error"
                                  ? "bg-red-500"
                                  : status === "posting"
                                  ? "bg-blue-500 animate-pulse"
                                  : "bg-gray-400"
                              }`}
                            />
                            <span>
                              {platform?.name}:{" "}
                              {status === "success"
                                ? "✓ Posted"
                                : status === "error"
                                ? "✗ Failed"
                                : status === "posting"
                                ? "Posting..."
                                : "Pending..."}
                            </span>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}

                <div className="flex gap-3">
                  <Button
                    onClick={handlePostNow}
                    disabled={isPosting || Object.keys(generatedContent).length === 0}
                    className="flex-1 bg-gradient-primary hover:shadow-glow transition-all duration-300"
                  >
                    {isPosting ? (
                      <>
                        <Zap className="w-4 h-4 mr-2 animate-spin" />
                        Posting...
                      </>
                    ) : (
                      <>
                    <Send className="w-4 h-4 mr-2" />
                    Post Now
                      </>
                    )}
                  </Button>
                  <Button
                    data-testid="schedule-button"
                    onClick={handleSchedulePost}
                    variant="outline"
                    className="flex-1"
                    disabled={!scheduleDate || !scheduleTime || isPosting || Object.keys(generatedContent).length === 0}
                  >
                    {isPosting ? (
                      <>
                        <Zap className="w-4 h-4 mr-2 animate-spin" />
                        Scheduling...
                      </>
                    ) : (
                      <>
                    <Calendar className="w-4 h-4 mr-2" />
                    Schedule
                      </>
                    )}
                  </Button>
                </div>
                <Button
                  data-testid="save-draft-button"
                  onClick={handleSaveDraft}
                  variant="ghost"
                  className="w-full"
                  disabled={isSavingDraft || isPosting || Object.keys(generatedContent).length === 0}
                >
                  <Save className="w-4 h-4 mr-2" />
                  {isSavingDraft ? "Saving draft..." : "Save as draft"}
                </Button>
              </CardContent>
            </Card>
          )}
        </div>
      </div>
    </div>
  );
}
