import { useState, useEffect } from "react";
import { useParams, useNavigate } from "react-router-dom";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Textarea } from "@/components/ui/textarea";
import { Label } from "@/components/ui/label";
import { Checkbox } from "@/components/ui/checkbox";
import { Calendar } from "@/components/ui/calendar";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { Input } from "@/components/ui/input";
import { 
  ArrowLeft,
  Calendar as CalendarIcon,
  Clock,
  Save,
  Send,
  Eye,
  Trash2,
  AlertCircle
} from "lucide-react";
import { cn } from "@/lib/utils";
import { format } from "date-fns";
import { useToast } from "@/hooks/use-toast";

// Mock data - in real app this would come from backend API
const mockPosts = [
  {
    id: 1,
    content: "🚀 Just launched our new AI-powered social media tool! Game-changing automation for content creators.",
    platforms: ["LinkedIn", "X", "Reddit"],
    status: "published",
    publishedAt: "2024-01-15T10:30:00Z",
  },
  {
    id: 2,
    content: "Building the future of social media management with intelligent automation. Here's what we're working on:\n\n• AI-powered content generation\n• Multi-platform optimization\n• Advanced scheduling\n• Real-time analytics\n\nWhat features would you like to see next?",
    platforms: ["LinkedIn", "X"],
    status: "scheduled",
    scheduledFor: "2024-01-16T14:00:00Z",
  }
];

const platforms = [
  { id: "LinkedIn", name: "LinkedIn", color: "bg-blue-600" },
  { id: "X", name: "X (Twitter)", color: "bg-gray-900" },
  { id: "Reddit", name: "Reddit", color: "bg-orange-600" }
];

export default function EditPost() {
  const { id } = useParams();
  const navigate = useNavigate();
  const { toast } = useToast();
  
  const [post, setPost] = useState<any>(null);
  const [content, setContent] = useState("");
  const [selectedPlatforms, setSelectedPlatforms] = useState<string[]>([]);
  const [scheduledDate, setScheduledDate] = useState<Date>();
  const [scheduledTime, setScheduledTime] = useState("");
  const [isLoading, setIsLoading] = useState(false);

  useEffect(() => {
    // Find post by ID (in real app, fetch from backend API)
    const foundPost = mockPosts.find(p => p.id === parseInt(id || "0"));
    if (foundPost) {
      setPost(foundPost);
      setContent(foundPost.content);
      setSelectedPlatforms(foundPost.platforms);
      
      if (foundPost.scheduledFor) {
        const scheduleDate = new Date(foundPost.scheduledFor);
        setScheduledDate(scheduleDate);
        setScheduledTime(format(scheduleDate, "HH:mm"));
      }
    } else {
      toast({
        title: "Post not found",
        description: "The post you're looking for doesn't exist.",
        variant: "destructive"
      });
      navigate("/history");
    }
  }, [id, navigate, toast]);

  const handlePlatformToggle = (platformId: string, checked: boolean) => {
    if (checked) {
      setSelectedPlatforms([...selectedPlatforms, platformId]);
    } else {
      setSelectedPlatforms(selectedPlatforms.filter(p => p !== platformId));
    }
  };

  // Get minimum time for today's date (current time + 1 minute buffer)
  const getMinTime = () => {
    const today = new Date().toISOString().split('T')[0];
    if (scheduledDate && scheduledDate.toISOString().split('T')[0] === today) {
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
    if (scheduledDate && scheduledTime) {
      const minTime = getMinTime();
      if (scheduledTime < minTime) {
        setScheduledTime(minTime);
      }
    }
  }, [scheduledDate]);

  const handleSave = async () => {
    if (!content.trim()) {
      toast({
        title: "Content required",
        description: "Please add some content to your post.",
        variant: "destructive"
      });
      return;
    }

    if (selectedPlatforms.length === 0) {
      toast({
        title: "Select platforms",
        description: "Please select at least one platform to post to.",
        variant: "destructive"
      });
      return;
    }

    // Validate scheduled date/time if post is scheduled
    if (post?.status === "scheduled" && scheduledDate && scheduledTime) {
      const scheduledDateTime = new Date(`${scheduledDate.toISOString().split('T')[0]}T${scheduledTime}`);
      const now = new Date();
      
      if (scheduledDateTime <= now) {
        toast({
          title: "Invalid schedule time",
          description: "Cannot schedule posts for past dates or times. Please select a future date and time.",
          variant: "destructive"
        });
        return;
      }
    }

    setIsLoading(true);

    // Simulate API call
    await new Promise(resolve => setTimeout(resolve, 1000));

    toast({
      title: "Post saved",
      description: "Your post has been updated successfully.",
    });

    setIsLoading(false);
    navigate("/history");
  };

  const handleDelete = async () => {
    if (!confirm("Are you sure you want to delete this post? This action cannot be undone.")) {
      return;
    }

    setIsLoading(true);
    await new Promise(resolve => setTimeout(resolve, 1000));

    toast({
      title: "Post deleted",
      description: "Your post has been deleted successfully.",
    });

    navigate("/history");
  };

  const getCharacterCount = (platform: string) => {
    switch (platform) {
      case "X":
        return 280;
      case "LinkedIn":
        return 3000;
      case "Reddit":
        return 40000;
      default:
        return 280;
    }
  };

  const isOverLimit = (platform: string) => {
    return content.length > getCharacterCount(platform);
  };

  if (!post) {
    return (
      <div className="flex items-center justify-center min-h-[60vh]">
        <div className="text-center space-y-4">
          <AlertCircle className="w-12 h-12 mx-auto text-muted-foreground" />
          <h2 className="text-xl font-semibold">Post not found</h2>
          <Button onClick={() => navigate("/history")} variant="outline">
            <ArrowLeft className="w-4 h-4 mr-2" />
            Back to History
          </Button>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-6 animate-fade-in">
      {/* Header */}
      <div className="flex items-center gap-4">
        <Button 
          variant="ghost" 
          size="icon" 
          onClick={() => navigate("/history")}
          className="hover-scale"
        >
          <ArrowLeft className="w-4 h-4" />
        </Button>
        <div className="flex-1">
          <h1 className="text-3xl font-bold">Edit Post</h1>
          <p className="text-muted-foreground">Update your content and settings</p>
        </div>
        <div className="flex items-center gap-2">
          <Badge className={post.status === "scheduled" ? "bg-warning/20 text-warning border-warning/20" : "bg-success/20 text-success border-success/20"}>
            {post.status}
          </Badge>
        </div>
      </div>

      <div className="grid lg:grid-cols-3 gap-6">
        {/* Content Editor */}
        <div className="lg:col-span-2 space-y-6">
          <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
            <CardHeader>
              <CardTitle>Content</CardTitle>
              <CardDescription>Edit your post content</CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div>
                <Label htmlFor="content">Post Content</Label>
                <Textarea
                  id="content"
                  value={content}
                  onChange={(e) => setContent(e.target.value)}
                  placeholder="Write your post content here..."
                  className="min-h-32 bg-background/50 resize-none"
                />
                <div className="flex justify-between items-center mt-2 text-sm text-muted-foreground">
                  <span>{content.length} characters</span>
                  <div className="flex gap-4">
                    {selectedPlatforms.map(platform => (
                      <span 
                        key={platform}
                        className={cn(
                          "font-medium",
                          isOverLimit(platform) ? "text-destructive" : "text-muted-foreground"
                        )}
                      >
                        {platform}: {content.length}/{getCharacterCount(platform)}
                      </span>
                    ))}
                  </div>
                </div>
              </div>
            </CardContent>
          </Card>

          {/* Platform Selection */}
          <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
            <CardHeader>
              <CardTitle>Platforms</CardTitle>
              <CardDescription>Select which platforms to publish to</CardDescription>
            </CardHeader>
            <CardContent>
              <div className="space-y-4">
                {platforms.map((platform) => (
                  <div key={platform.id} className="flex items-center space-x-3">
                    <Checkbox
                      id={platform.id}
                      checked={selectedPlatforms.includes(platform.id)}
                      onCheckedChange={(checked) => 
                        handlePlatformToggle(platform.id, checked as boolean)
                      }
                    />
                    <div className="flex items-center gap-3 flex-1">
                      <div className={cn("w-3 h-3 rounded-full", platform.color)} />
                      <Label htmlFor={platform.id} className="font-medium cursor-pointer">
                        {platform.name}
                      </Label>
                      {isOverLimit(platform.id) && selectedPlatforms.includes(platform.id) && (
                        <Badge variant="destructive" className="text-xs">
                          Over limit
                        </Badge>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </CardContent>
          </Card>
        </div>

        {/* Sidebar */}
        <div className="space-y-6">
          {/* Schedule Settings */}
          {post.status === "scheduled" && (
            <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
              <CardHeader>
                <CardTitle>Schedule</CardTitle>
                <CardDescription>Update when to publish this post</CardDescription>
              </CardHeader>
              <CardContent className="space-y-4">
                <div>
                  <Label>Date</Label>
                  <Popover>
                    <PopoverTrigger asChild>
                      <Button
                        variant="outline"
                        className={cn(
                          "w-full justify-start text-left font-normal bg-background/50",
                          !scheduledDate && "text-muted-foreground"
                        )}
                      >
                        <CalendarIcon className="mr-2 h-4 w-4" />
                        {scheduledDate ? format(scheduledDate, "PPP") : "Pick a date"}
                      </Button>
                    </PopoverTrigger>
                    <PopoverContent className="w-auto p-0 bg-popover/95 backdrop-blur-md">
                      <Calendar
                        mode="single"
                        selected={scheduledDate}
                        onSelect={setScheduledDate}
                        initialFocus
                        disabled={(date) => date < new Date(new Date().setHours(0, 0, 0, 0))}
                      />
                    </PopoverContent>
                  </Popover>
                </div>
                <div>
                  <Label htmlFor="time">Time</Label>
                  <Input
                    id="time"
                    type="time"
                    value={scheduledTime}
                    onChange={(e) => setScheduledTime(e.target.value)}
                    min={getMinTime()}
                    className="bg-background/50"
                  />
                </div>
              </CardContent>
            </Card>
          )}

          {/* Actions */}
          <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
            <CardHeader>
              <CardTitle>Actions</CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              <Button 
                onClick={handleSave}
                disabled={isLoading}
                className="w-full bg-gradient-primary hover:shadow-glow transition-all duration-300"
              >
                <Save className="w-4 h-4 mr-2" />
                Save Changes
              </Button>
              
              {post.status === "scheduled" && (
                <Button 
                  variant="outline" 
                  className="w-full"
                  disabled={isLoading}
                >
                  <Send className="w-4 h-4 mr-2" />
                  Publish Now
                </Button>
              )}
              
              <Button 
                variant="outline" 
                className="w-full"
                onClick={() => navigate("/history")}
              >
                <Eye className="w-4 h-4 mr-2" />
                Preview
              </Button>
              
              <Button 
                variant="destructive" 
                className="w-full"
                onClick={handleDelete}
                disabled={isLoading}
              >
                <Trash2 className="w-4 h-4 mr-2" />
                Delete Post
              </Button>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>
  );
}