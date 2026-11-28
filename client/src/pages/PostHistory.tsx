import { useState, useEffect } from "react";
import { Link } from "react-router-dom";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import Logo from "@/components/Logo";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { 
  Search,
  Filter,
  Calendar,
  MoreHorizontal,
  CheckCircle2,
  Clock,
  AlertCircle,
  XCircle,
  Edit3,
  Trash2,
  RotateCcw,
  ExternalLink,
  TrendingUp,
  Loader2
} from "lucide-react";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import api from "@/lib/api";
import { PLATFORMS } from "@/lib/platforms";
import { useToast } from "@/hooks/use-toast";
import { getErrorMessage, getResponseMessage } from "@/lib/apiMessages";

export default function PostHistory() {
  const [searchTerm, setSearchTerm] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [platformFilter, setPlatformFilter] = useState("all");
  const [posts, setPosts] = useState<any[]>([]);
  const [loading, setLoading] = useState(true);
  const { toast } = useToast();

  // Cancel a queued post, or put a failed one back in the queue.
  const scheduledAction = async (post: any, action: "cancel" | "retry") => {
    try {
      const res =
        action === "cancel"
          ? await api.delete(`/access/general/scheduled/${post.scheduledId}`)
          : await api.patch(`/access/general/scheduled/${post.scheduledId}`, {});
      const draft = post.status === "draft";
      toast({
        title: action === "cancel" ? (draft ? "Draft deleted" : "Post cancelled") : "Post requeued",
        description: draft && action === "cancel" ? "The draft was removed." : getResponseMessage(res, "Done."),
      });
      setPosts((prev) =>
        action === "cancel"
          ? prev.filter((p) => p.id !== post.id)
          : prev.map((p) => (p.id === post.id ? { ...p, status: "scheduled", error: null } : p))
      );
    } catch (err) {
      toast({ title: "Action failed", description: getErrorMessage(err, "Please try again."), variant: "destructive" });
    }
  };
  

  const getStatusIcon = (status: string) => {
    switch (status) {
      case "published":
        return <CheckCircle2 className="w-4 h-4 text-success" />;
      case "scheduled":
        return <Clock className="w-4 h-4 text-warning" />;
      case "failed":
        return <XCircle className="w-4 h-4 text-destructive" />;
      case "draft":
        return <AlertCircle className="w-4 h-4 text-muted-foreground" />;
      default:
        return null;
    }
  };

  const getStatusColor = (status: string) => {
    switch (status) {
      case "published":
        return "bg-success/20 text-success border-success/20";
      case "scheduled":
        return "bg-warning/20 text-warning border-warning/20";
      case "failed":
        return "bg-destructive/20 text-destructive border-destructive/20";
      case "draft":
        return "bg-muted/20 text-muted-foreground border-muted/20";
      default:
        return "bg-muted/20 text-muted-foreground border-muted/20";
    }
  };

  const getPerformanceIcon = (performance: string) => {
    if (performance === "high") {
      return <TrendingUp className="w-4 h-4 text-success" />;
    }
    return null;
  };

  const formatDate = (dateString: string) => {
    return new Date(dateString).toLocaleDateString("en-US", {
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit"
    });
  };

  // Fetch posts from API
  useEffect(() => {
    const fetchPosts = async () => {
      try {
        setLoading(true);
        const response = await api.get('/access/general/allPosts');
        
        if (response.data?.success && response.data?.userShare) {
          const postsData = response.data.userShare;
          // Backend rows are { id, text, platform, createdAt, postId }; the UI
          // was written against a richer shape, so normalise here.
          const normalised = (Array.isArray(postsData) ? postsData : []).map((row: any) => ({
            id: row.id,
            content: row.text ?? "",
            platforms: row.platform ? [row.platform] : [],
            status: "published",
            publishedAt: row.createdAt,
            postId: row.postId ?? null,
            engagement: { views: 0, likes: 0, shares: 0, comments: 0 },
            performance: "normal",
          }));
          // Posts still waiting in the scheduler (or that failed) come from
          // /access/general/scheduled; published ones are already above.
          let queued: any[] = [];
          try {
            const sched = await api.get('/access/general/scheduled');
            queued = (sched.data?.scheduledPosts ?? [])
              .filter((p: any) => p.status !== "published")
              .map((p: any) => ({
                id: `scheduled-${p.id}`,
                scheduledId: p.id,
                content: p.text || p.title || "",
                platforms: [PLATFORMS.find((x) => x.id === p.platform)?.historyLabel ?? p.platform],
                status: p.status === "failed" ? "failed" : p.status === "draft" ? "draft" : "scheduled",
                // Drafts have no time; they show when they were saved.
                scheduledFor: p.status === "draft" ? null : p.scheduledAt,
                savedAt: p.status === "draft" ? p.createdAt : null,
                error: p.status === "failed" ? p.lastError : null,
                engagement: { views: 0, likes: 0, shares: 0, comments: 0 },
                performance: "normal",
              }));
          } catch (e) {
            console.warn('Could not load scheduled posts', e);
          }
          setPosts([...queued, ...normalised]);
        } else {
          console.warn('Unexpected response format:', response.data);
          setPosts([]);
        }
      } catch (error: any) {
        console.error('Error fetching posts:', error);
        setPosts([]);
      } finally {
        setLoading(false);
      }
    };

    fetchPosts();
  }, []);

  const filteredPosts = posts.filter(post => {
    const matchesSearch = post.content?.toLowerCase().includes(searchTerm.toLowerCase()) || false;
    const matchesStatus = statusFilter === "all" || post.status === statusFilter;
    const matchesPlatform = platformFilter === "all" || post.platforms?.includes(platformFilter) || false;
    return matchesSearch && matchesStatus && matchesPlatform;
  });

  return (
    <div className="space-y-6 animate-fade-in">
      {/* Header */}
      <div className="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-4">
        <div className="flex items-center gap-3">
          <Logo size="lg" />
          <div>
            <h1 className="text-3xl font-bold">Post History</h1>
            <p className="text-muted-foreground">Manage all your posts across platforms</p>
          </div>
        </div>
        <Button asChild className="bg-gradient-primary hover:shadow-glow transition-all duration-300">
          <Link to="/dashboard/new">Create New Post</Link>
        </Button>
      </div>

      {/* Filters */}
      <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
        <CardContent className="pt-6">
          <div className="flex flex-col sm:flex-row gap-4">
            <div className="relative flex-1">
              <Search className="absolute left-3 top-1/2 transform -translate-y-1/2 text-muted-foreground w-4 h-4" />
              <Input
                placeholder="Search posts..."
                value={searchTerm}
                onChange={(e) => setSearchTerm(e.target.value)}
                className="pl-10 bg-background/50"
              />
            </div>
            <Select value={statusFilter} onValueChange={setStatusFilter}>
              <SelectTrigger className="w-full sm:w-40 bg-background/50">
                <SelectValue placeholder="Status" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Status</SelectItem>
                <SelectItem value="published">Published</SelectItem>
                <SelectItem value="scheduled">Scheduled</SelectItem>
                <SelectItem value="draft">Draft</SelectItem>
                <SelectItem value="failed">Failed</SelectItem>
              </SelectContent>
            </Select>
            <Select value={platformFilter} onValueChange={setPlatformFilter}>
              <SelectTrigger className="w-full sm:w-40 bg-background/50">
                <SelectValue placeholder="Platform" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">All Platforms</SelectItem>
                {PLATFORMS.map((p) => (
                  <SelectItem key={p.id} value={p.historyLabel}>
                    {p.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </CardContent>
      </Card>

      {/* Posts List */}
      <div className="space-y-4">
        {filteredPosts.map((post, index) => (
          <Card key={post.id} data-testid="history-post" data-status={post.status} className="bg-gradient-card backdrop-blur-glass border-border/50 hover:shadow-glass transition-all duration-300" style={{ animationDelay: `${index * 0.1}s` }}>
            <CardContent className="p-6">
              <div className="space-y-4">
                {/* Header */}
                <div className="flex items-start justify-between">
                  <div className="flex-1">
                    <p className="font-medium text-lg mb-2 line-clamp-2">{post.content}</p>
                    <div className="flex items-center gap-4 text-sm text-muted-foreground">
                      <div className="flex items-center gap-2">
                        {getStatusIcon(post.status)}
                        <Badge className={getStatusColor(post.status)}>
                          {post.status}
                        </Badge>
                      </div>
                      {post.publishedAt && (
                        <div className="flex items-center gap-1">
                          <Calendar className="w-4 h-4" />
                          <span>Published {formatDate(post.publishedAt)}</span>
                        </div>
                      )}
                      {post.scheduledFor && (
                        <div className="flex items-center gap-1">
                          <Clock className="w-4 h-4" />
                          <span>Scheduled for {formatDate(post.scheduledFor)}</span>
                        </div>
                      )}
                      {post.savedAt && (
                        <div className="flex items-center gap-1">
                          <Calendar className="w-4 h-4" />
                          <span>Saved {formatDate(post.savedAt)}</span>
                        </div>
                      )}
                      {post.error && (
                        <span className="text-destructive">Error: {post.error}</span>
                      )}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    {getPerformanceIcon(post.performance)}
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button variant="ghost" size="icon">
                          <MoreHorizontal className="w-4 h-4" />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end" className="bg-popover/95 backdrop-blur-md">
                                                 <DropdownMenuItem asChild>
                           <Link to={`/dashboard/history/edit/${post.id}`}>
                             <Edit3 className="w-4 h-4 mr-2" />
                             Edit
                           </Link>
                         </DropdownMenuItem>
                        <DropdownMenuItem>
                          <ExternalLink className="w-4 h-4 mr-2" />
                          View on Platform
                        </DropdownMenuItem>
                        {post.status === "failed" && post.scheduledId && (
                          <DropdownMenuItem onClick={() => scheduledAction(post, "retry")}>
                            <RotateCcw className="w-4 h-4 mr-2" />
                            Retry
                          </DropdownMenuItem>
                        )}
                        {post.scheduledId && (
                          <DropdownMenuItem className="text-destructive" onClick={() => scheduledAction(post, "cancel")}>
                            <XCircle className="w-4 h-4 mr-2" />
                            {post.status === "draft" ? "Delete draft" : "Cancel scheduled post"}
                          </DropdownMenuItem>
                        )}
                        <DropdownMenuItem className="text-destructive">
                          <Trash2 className="w-4 h-4 mr-2" />
                          Delete
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                </div>

                {/* Platforms */}
                <div className="flex items-center gap-2">
                  <span className="text-sm text-muted-foreground">Platforms:</span>
                  <div className="flex gap-2">
                    {post.platforms.map((platform) => (
                      <Badge key={platform} variant="outline" className="text-xs">
                        {platform}
                      </Badge>
                    ))}
                  </div>
                </div>

                {/* Engagement Stats */}
                {post.status === "published" && (
                  <div className="grid grid-cols-2 sm:grid-cols-4 gap-4 pt-4 border-t border-border/50">
                    <div className="text-center">
                      <p className="text-lg font-semibold">{post.engagement.views.toLocaleString()}</p>
                      <p className="text-xs text-muted-foreground">Views</p>
                    </div>
                    <div className="text-center">
                      <p className="text-lg font-semibold">{post.engagement.likes}</p>
                      <p className="text-xs text-muted-foreground">Likes</p>
                    </div>
                    <div className="text-center">
                      <p className="text-lg font-semibold">{post.engagement.shares}</p>
                      <p className="text-xs text-muted-foreground">Shares</p>
                    </div>
                    <div className="text-center">
                      <p className="text-lg font-semibold">{post.engagement.comments}</p>
                      <p className="text-xs text-muted-foreground">Comments</p>
                    </div>
                  </div>
                )}
              </div>
            </CardContent>
          </Card>
        ))}
      </div>

      {/* Loading State */}
      {loading && (
        <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
          <CardContent className="py-12 text-center">
            <Loader2 className="w-12 h-12 mx-auto mb-4 text-primary animate-spin" />
            <h3 className="text-lg font-semibold mb-2">Loading posts...</h3>
          </CardContent>
        </Card>
      )}

      {/* Empty State - No posts made */}
      {!loading && posts.length === 0 && (
        <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
          <CardContent className="py-12 text-center">
            <Search className="w-12 h-12 mx-auto mb-4 text-muted-foreground opacity-50" />
            <h3 className="text-lg font-semibold mb-2">No posts made</h3>
            <p className="text-muted-foreground mb-4">You haven't created any posts yet</p>
            <Button asChild className="bg-gradient-primary hover:shadow-glow transition-all duration-300">
              <Link to="/dashboard/new">Create Your First Post</Link>
            </Button>
          </CardContent>
        </Card>
      )}

      {/* No posts found (filtered) */}
      {!loading && posts.length > 0 && filteredPosts.length === 0 && (
        <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
          <CardContent className="py-12 text-center">
            <Search className="w-12 h-12 mx-auto mb-4 text-muted-foreground opacity-50" />
            <h3 className="text-lg font-semibold mb-2">No posts found</h3>
            <p className="text-muted-foreground">Try adjusting your search or filters</p>
          </CardContent>
        </Card>
      )}
    </div>
  );
}