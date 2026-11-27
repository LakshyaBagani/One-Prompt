import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { 
  PlusCircle, 
  TrendingUp, 
  Users, 
  BarChart3, 
  Clock,
  CheckCircle2,
  AlertCircle
} from "lucide-react";
import { Link } from "react-router-dom";
import Logo from "@/components/Logo";

export default function Dashboard() {
  const recentPosts = [
    
  ];

  const stats = [
    
  ];

  return (
    <div className="space-y-8 animate-fade-in">
      {/* Hero Section */}
      <div className="relative">
        <div className="absolute inset-0 bg-gradient-primary opacity-10 rounded-2xl blur-3xl"></div>
        <Card className="relative bg-gradient-glass backdrop-blur-glass border-glass-border">
          <CardHeader className="pb-4">
            <div className="flex items-center justify-between">
              <div>
                <CardTitle className="text-3xl font-bold mb-2">
                  Welcome back! 👋
                </CardTitle>
                <CardDescription className="text-lg text-muted-foreground">
                  Ready to create amazing content across all your platforms?
                </CardDescription>
              </div>
              <div className="hidden md:block">
                <div className="w-16 h-16 bg-gradient-primary rounded-2xl flex items-center justify-center animate-float">
                  <Logo size="lg" />
                </div>
              </div>
            </div>
          </CardHeader>
          <CardContent>
            <div className="flex flex-col sm:flex-row gap-4">
              <Button asChild size="lg" className="bg-gradient-primary hover:shadow-glow transition-all duration-300">
                <Link to="/dashboard/new">
                  <PlusCircle className="mr-2 h-5 w-5" />
                  Create New Post
                </Link>
              </Button>
                             <Button variant="outline" size="lg" asChild>
                 <Link to="/dashboard/analytics">
                   <BarChart3 className="mr-2 h-5 w-5" />
                   View Analytics
                 </Link>
               </Button>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Stats Grid */}
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-6">
        {stats.map((stat, index) => (
          <Card key={stat.label} className="bg-gradient-card backdrop-blur-glass border-border/50 hover:shadow-glass transition-all duration-300" style={{ animationDelay: `${index * 0.1}s` }}>
            <CardContent className="p-6">
              <div className="flex items-center justify-between">
                <div>
                  <p className="text-sm text-muted-foreground">{stat.label}</p>
                  <p className="text-2xl font-bold">{stat.value}</p>
                  <p className="text-sm text-success font-medium">{stat.change}</p>
                </div>
                <div className="w-12 h-12 bg-primary/20 rounded-lg flex items-center justify-center">
                  <stat.icon className="w-6 h-6 text-primary" />
                </div>
              </div>
            </CardContent>
          </Card>
        ))}
      </div>

      {/* Recent Posts */}
      <Card className="bg-gradient-card backdrop-blur-glass border-border/50">
        <CardHeader>
          <div className="flex items-center justify-between">
            <div>
              <CardTitle>Recent Posts</CardTitle>
              <CardDescription>Your latest content across all platforms</CardDescription>
            </div>
                         <Button variant="outline" asChild>
               <Link to="/dashboard/history">View All</Link>
             </Button>
          </div>
        </CardHeader>
        <CardContent>
          <div className="space-y-4">
            {recentPosts.map((post) => (
              <div key={post.id} className="flex items-start space-x-4 p-4 bg-muted/30 rounded-lg border border-border/30 hover:bg-muted/50 transition-colors">
                <div className="flex-1">
                  <p className="font-medium mb-2">{post.content}</p>
                  <div className="flex items-center gap-4 text-sm text-muted-foreground">
                    <div className="flex items-center gap-2">
                      <span>Platforms:</span>
                      <div className="flex gap-1">
                        {post.platforms.map((platform) => (
                          <Badge key={platform} variant="secondary" className="text-xs">
                            {platform}
                          </Badge>
                        ))}
                      </div>
                    </div>
                    <div className="flex items-center gap-1">
                      {post.status === "published" && <CheckCircle2 className="w-4 h-4 text-success" />}
                      {post.status === "scheduled" && <Clock className="w-4 h-4 text-warning" />}
                      {post.status === "draft" && <AlertCircle className="w-4 h-4 text-muted-foreground" />}
                      <span className="capitalize">{post.status}</span>
                    </div>
                    {post.publishedAt && <span>{post.publishedAt}</span>}
                    {post.scheduledFor && <span>{post.scheduledFor}</span>}
                  </div>
                  {post.engagement && (
                    <div className="flex items-center gap-4 mt-2 text-sm text-muted-foreground">
                      <span>{post.engagement.likes} likes</span>
                      <span>{post.engagement.shares} shares</span>
                      <span>{post.engagement.comments} comments</span>
                    </div>
                  )}
                </div>
              </div>
            ))}
          </div>
        </CardContent>
      </Card>
    </div>
  );
}