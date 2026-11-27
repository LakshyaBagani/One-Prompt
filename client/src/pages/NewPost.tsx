import { useState, useEffect } from "react";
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
  Upload,
  Calendar,
  Send,
  Image as ImageIcon,
  Video,
  FileText,
  Target,
  Zap,
  Sparkles,
} from "lucide-react";
import Logo from "@/components/Logo";
import api from "@/lib/api";
import { useToast } from "@/hooks/use-toast";

const platforms = [
  {
    id: "linkedin",
    name: "LinkedIn",
    color: "bg-blue-600",
    textColor: "text-white",
    limit: 3000,
  },
  {
    id: "twitter",
    name: "X (Twitter)",
    color: "bg-black",
    textColor: "text-white",
    limit: 280,
  },
  {
    id: "reddit",
    name: "Reddit",
    color: "bg-orange-500",
    textColor: "text-white",
    limit: 40000,
  },
];

// Get OpenRouter API key from environment variables
const OPENROUTER_API_KEY = import.meta.env.VITE_OPENROUTER_API_KEY;

const SYSTEM_PROMPT = `System Prompt for Social Media Post Generation

You are an expert social media content generator for "One Prompt."
When given a user prompt (such as a topic, launch announcement, or idea), you will reply with a complete, ready-to-post social media message, formatted for maximum engagement and SEO on LinkedIn, Twitter/X, and Reddit.

Instructions:

Analyze the user input and identify the core message, call to action, and any relevant keywords.

Craft a post that is clear, concise, and audience-specific:
- LinkedIn: Professional, business-focused, industry insights, thought leadership (max 3000 characters)
- Twitter/X: Sharp, engaging, trending topics, viral potential (max 280 characters)
- Reddit: Community-focused, conversational, authentic, engaging (max 40000 characters)

Include platform-appropriate hashtags, keywords, and calls to action to enhance reach and searchability.

Begin the post with a strong, interactive hook (question, bold statement, or "Did you know?").

Where possible, prompt users to engage (e.g., "Share your thoughts below!" or "What do you think?").

Make language inclusive, engaging, and human—avoid jargon.

If relevant, incorporate emojis and trending hashtags for increased visibility.

IMPORTANT: Respect character limits strictly:
- LinkedIn: Maximum 3000 characters
- Twitter/X: Maximum 280 characters  
- Reddit: Maximum 40000 characters

Return the final formatted post for each selected platform, marked with the platform name (e.g., "LinkedIn:", "Twitter:", "Reddit:").

Do not include anything unrelated to posting (e.g., analytics, scheduling, or technical details).

Ensure each platform's content is optimized for that specific audience and format.`;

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
  const [postingStatus, setPostingStatus] = useState<{
    [key: string]: "pending" | "posting" | "success" | "error";
  }>({});
  const [expandedContent, setExpandedContent] = useState<{
    [key: string]: boolean;
  }>({});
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

  const generateContent = async () => {
    if (!prompt.trim() || selectedPlatforms.length === 0) return;

    // Check if API key is configured
    if (!OPENROUTER_API_KEY) {
      setError(
        "OpenRouter API key is not configured. Please set VITE_OPENROUTER_API_KEY in your environment variables."
      );
      return;
    }

    setIsGenerating(true);
    setError("");
    setSuccess("");
    setExpandedContent({});

    try {
      const contentMap: { [key: string]: string } = {};

      // Generate content for each platform separately
      for (const platformId of selectedPlatforms) {
        const platform = platforms.find((p) => p.id === platformId);
        if (!platform) continue;

        const platformFilesData = platformFiles[platformId];
        const platformImages = platformFilesData?.images || [];
        const platformDocuments = platformFilesData?.documents || [];

        const platformSpecificPrompt = `Generate a social media post specifically for ${
          platform.name
        }.

User's content idea: ${prompt}

${
  platformImages.length > 0
    ? `Attached Images: ${platformImages.length} image(s) - Consider these when crafting your post content.`
    : ""
}
${
  platformDocuments.length > 0
    ? `Attached Documents: ${platformDocuments.length} document(s) - Reference these materials in your post.`
    : ""
}

Platform-specific requirements:
- Platform: ${platform.name}
- Character limit: ${platform.limit.toLocaleString()} characters
- Style: ${
          platform.id === "linkedin"
            ? "Professional, business-focused, industry insights"
            : platform.id === "twitter"
            ? "Sharp, engaging, trending topics"
            : "Community-focused, conversational, authentic"
        }

Please create ONE post for ${
          platform.name
        } only, optimized for this specific platform and audience. Do not include content for other platforms.`;

        const response = await fetch(
          "https://openrouter.ai/api/v1/chat/completions",
          {
            method: "POST",
            headers: {
              "Content-Type": "application/json",
              Authorization: `Bearer ${OPENROUTER_API_KEY}`,
              "HTTP-Referer": window.location.origin,
              "X-Title": "OnePrompt",
            },
            body: JSON.stringify({
              model: "openai/gpt-oss-20b:free",
              messages: [
                {
                  role: "system",
                  content: SYSTEM_PROMPT,
                },
                {
                  role: "user",
                  content: platformSpecificPrompt,
                },
              ],
              max_tokens: 1000,
              temperature: 0.7,
            }),
          }
        );

        if (!response.ok) {
          let errorMessage = "";
          if (response.status === 402) {
            errorMessage =
              "API request failed: Payment Required (402). This usually means the OpenRouter API key has run out of credits or the account needs to be upgraded. Please check your OpenRouter account status.";
          } else if (response.status === 401) {
            errorMessage =
              "API request failed: Unauthorized (401). Please check if the API key is valid.";
          } else if (response.status === 429) {
            errorMessage =
              "API request failed: Rate Limited (429). Please wait a moment and try again.";
          } else {
            errorMessage = `API request failed: ${response.status} - ${response.statusText}`;
          }

          // Try to get more error details from the response
          try {
            const errorData = await response.json();
            if (errorData.error) {
              errorMessage += `\n\nAPI Error Details: ${JSON.stringify(
                errorData.error,
                null,
                2
              )}`;
            }
          } catch (parseError) {
            // If we can't parse the error response, just use the basic message
          }

          throw new Error(errorMessage);
        }

        const data = await response.json();
        const generatedText = data.choices[0]?.message?.content || "";

        // Clean the generated text (remove any platform markers if they exist)
        const cleanContent = generatedText
          .replace(/^(LinkedIn|Twitter|Reddit|X):\s*/i, "")
          .replace(/^#\s*/, "")
          .trim();

        contentMap[platformId] = cleanContent;

        // Add a small delay between API calls to avoid rate limiting
        if (
          selectedPlatforms.indexOf(platformId) <
          selectedPlatforms.length - 1
        ) {
          await new Promise((resolve) => setTimeout(resolve, 500));
        }
      }

      setGeneratedContent(contentMap);
      setSuccess(
        `Successfully generated content for ${
          selectedPlatforms.length
        } platform${selectedPlatforms.length > 1 ? "s" : ""}!`
      );
    } catch (err) {
      console.error("Error generating content:", err);
      setError(
        err instanceof Error ? err.message : "Failed to generate content"
      );

      // Fallback to mock content if API fails
      const mockContent: { [key: string]: string } = {};
      selectedPlatforms.forEach((platformId) => {
        const platform = platforms.find((p) => p.id === platformId);
        if (platform) {
          if (platformId === "linkedin") {
            mockContent[
              platformId
            ] = `🚀 ${prompt}\n\nThis is how we're revolutionizing social media management with AI. What are your thoughts on the future of automated content creation?\n\n#AI #SocialMedia #Innovation #Tech`;
          } else if (platformId === "twitter") {
            mockContent[platformId] = `🚀 ${prompt.slice(
              0,
              200
            )}...\n\n#AI #SocialMedia #Tech`;
          } else if (platformId === "reddit") {
            mockContent[
              platformId
            ] = `# ${prompt}\n\nHey everyone! I wanted to share some thoughts about ${prompt.toLowerCase()}.\n\nThis is particularly interesting because it shows how AI is changing the way we approach content creation. What do you all think?\n\nI'd love to hear your experiences and thoughts in the comments below!`;
          }
        }
      });

      setGeneratedContent(mockContent);
    } finally {
      setIsGenerating(false);
    }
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
          const hasFiles = platformImages.length > 0 || platformDocuments.length > 0;

          let response;

          // LinkedIn has separate endpoints for text-only vs image/video posts
          if (platformId === "linkedin") {
            if (hasFiles) {
              // LinkedIn image/video endpoint: /access/linkedin/imgVideoShare
              // Body: FormData with 'caption' and 'files' (max 10 files)
              const formData = new FormData();
              formData.append("caption", content);
              
              // Combine images and documents as 'files' (LinkedIn accepts both)
              const allFiles = [...platformImages, ...platformDocuments];
              
              // Limit to 10 files (LinkedIn's limit)
              const filesToUpload = allFiles.slice(0, 10);
              filesToUpload.forEach((file) => {
                formData.append("files", file);
              });

              response = await api.post(`/access/linkedin/imgVideoShare`, formData);
            } else {
              // LinkedIn text-only endpoint: /access/linkedin/textShare
              // Body: JSON with 'text' field
              response = await api.post(`/access/linkedin/textShare`, {
                text: content,
              });
            }
          } else {
            // Other platforms (Twitter, Reddit) - use generic endpoint
            const formData = new FormData();
            formData.append("content", content);
            formData.append("scheduledFor", scheduledDateTime.toISOString());

            // Append images
            platformImages.forEach((image) => {
              formData.append("images", image);
            });

            // Append documents
            platformDocuments.forEach((document) => {
              formData.append("documents", document);
            });

            response = await api.post(`/access/${platformId}/post`, formData);
          }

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
          .map((r) => r.platform)
          .join(", ");
        setError(
          `Failed to schedule posts for: ${errorPlatforms}. Please try again.`
        );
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
          const hasFiles = platformImages.length > 0 || platformDocuments.length > 0;

          let response;

          // LinkedIn has separate endpoints for text-only vs image/video posts
          if (platformId === "linkedin") {
            if (hasFiles) {
              // LinkedIn image/video endpoint: /access/linkedin/imgVideoShare
              // Body: FormData with 'caption' and 'files' (max 10 files)
              const formData = new FormData();
              formData.append("caption", content);
              
              // Combine images and documents as 'files' (LinkedIn accepts both)
              const allFiles = [...platformImages, ...platformDocuments];
              
              // Limit to 10 files (LinkedIn's limit)
              const filesToUpload = allFiles.slice(0, 10);
              filesToUpload.forEach((file) => {
                formData.append("files", file);
              });

              response = await api.post(`/access/linkedin/imgVideoShare`, formData);
            } else {
              // LinkedIn text-only endpoint: /access/linkedin/textShare
              // Body: JSON with 'text' field
              response = await api.post(`/access/linkedin/textShare`, {
                text: content,
              });
            }
          } else {
            // Other platforms (Twitter, Reddit) - use generic endpoint
            const formData = new FormData();
            formData.append("content", content);

            // Append images
            platformImages.forEach((image) => {
              formData.append("images", image);
            });

            // Append documents
            platformDocuments.forEach((document) => {
              formData.append("documents", document);
            });

            response = await api.post(`/access/${platformId}/post`, formData);
          }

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
          .map((r) => r.platform)
          .join(", ");
        setError(
          `Failed to post to: ${errorPlatforms}. Please try again.`
        );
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
              {error.includes("402") && (
                <div className="mt-2 p-2 bg-amber-500/10 border border-amber-500/20 rounded text-xs text-amber-600">
                  <p>
                    <strong>Troubleshooting:</strong>
                  </p>
                  <ul className="list-disc list-inside mt-1 space-y-1">
                    <li>
                      Check your OpenRouter account at{" "}
                      <a
                        href="https://openrouter.ai/account"
                        target="_blank"
                        rel="noopener noreferrer"
                        className="underline"
                      >
                        openrouter.ai/account
                      </a>
                    </li>
                    <li>Verify you have sufficient credits</li>
                    <li>Check if your account needs verification</li>
                    <li>Ensure the API key is active and not expired</li>
                  </ul>
                </div>
              )}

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
              {Object.keys(generatedContent).length > 0 ? (
                <Tabs defaultValue={selectedPlatforms[0]} className="w-full">
                  <TabsList className="grid w-full grid-cols-3">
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
                                  onClick={() => {
                                    navigator.clipboard.writeText(content);
                                    // Show a brief success message
                                    const originalText = content;
                                    setGeneratedContent((prev) => ({
                                      ...prev,
                                      [platformId]: "✓ Copied to clipboard!",
                                    }));
                                    setTimeout(() => {
                                      setGeneratedContent((prev) => ({
                                        ...prev,
                                        [platformId]: originalText,
                                      }));
                                    }, 1000);
                                  }}
                                  className="h-6 w-6 p-0 bg-background/80 hover:bg-background text-xs"
                                  title="Copy to clipboard"
                                >
                                  📋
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

                          {/* Platform-Specific File Upload */}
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
              </CardContent>
            </Card>
          )}
        </div>
      </div>
    </div>
  );
}
