import { useState } from "react";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { 
  BarChart, 
  Bar, 
  XAxis, 
  YAxis, 
  CartesianGrid, 
  Tooltip, 
  ResponsiveContainer,
  PieChart,
  Pie,
  Cell,
  LineChart,
  Line,
  Area,
  AreaChart
} from "recharts";
import { 
  TrendingUp, 
  TrendingDown, 
  Users, 
  Eye, 
  Heart, 
  MessageCircle, 
  Share2, 
  Calendar,
  Target,
  Zap,
  BarChart3,
  PieChart as PieChartIcon
} from "lucide-react";

// Mock data for analytics
const platformData = [
  { name: "LinkedIn", posts: 45, engagement: 1250, reach: 8500, color: "#0077B5" },
  { name: "Twitter", posts: 32, engagement: 2100, reach: 12000, color: "#1DA1F2" },
  { name: "Reddit", posts: 18, engagement: 890, reach: 4500, color: "#FF4500" }
];

const engagementData = [
  { name: "Jan", likes: 400, comments: 240, shares: 180 },
  { name: "Feb", likes: 300, comments: 139, shares: 221 },
  { name: "Mar", likes: 200, comments: 980, shares: 229 },
  { name: "Apr", likes: 278, comments: 390, shares: 200 },
  { name: "May", likes: 189, comments: 480, shares: 218 },
  { name: "Jun", likes: 239, comments: 380, shares: 250 },
  { name: "Jul", likes: 349, comments: 430, shares: 210 }
];

const postPerformanceData = [
  { name: "AI Revolution", engagement: 95, reach: 12000, platform: "LinkedIn" },
  { name: "Tech Trends", engagement: 87, reach: 8500, platform: "Twitter" },
  { name: "Startup Tips", engagement: 92, reach: 15000, platform: "LinkedIn" },
  { name: "Coding Life", engagement: 78, reach: 6200, platform: "Reddit" },
  { name: "Future of Work", engagement: 89, reach: 9800, platform: "LinkedIn" }
];

const audienceData = [
  { name: "18-24", value: 25, color: "#8884d8" },
  { name: "25-34", value: 35, color: "#82ca9d" },
  { name: "35-44", value: 28, color: "#ffc658" },
  { name: "45-54", value: 12, color: "#ff7300" }
];

const timeData = [
  { time: "6 AM", engagement: 20 },
  { time: "9 AM", engagement: 45 },
  { time: "12 PM", engagement: 35 },
  { time: "3 PM", engagement: 60 },
  { time: "6 PM", engagement: 80 },
  { time: "9 PM", engagement: 55 }
];

export default function Analytics() {
  const [timeRange, setTimeRange] = useState("30d");

  const totalPosts = platformData.reduce((sum, platform) => sum + platform.posts, 0);
  const totalEngagement = platformData.reduce((sum, platform) => sum + platform.engagement, 0);
  const totalReach = platformData.reduce((sum, platform) => sum + platform.reach, 0);
  const avgEngagement = Math.round(totalEngagement / totalPosts);

  // Show "Coming Soon" for now - all dummy data is kept above for future use
  // Set this to false when ready to show analytics
  const showComingSoon = true;

  if (showComingSoon) {
    return (
      <div className="max-w-7xl mx-auto animate-fade-in">
        <div className="flex items-center justify-center min-h-[60vh]">
          <Card className="bg-gradient-glass backdrop-blur-glass border-glass-border p-12 max-w-md w-full">
            <CardContent className="flex flex-col items-center justify-center text-center space-y-6">
              <div className="w-20 h-20 rounded-full bg-primary/20 flex items-center justify-center">
                <BarChart3 className="w-10 h-10 text-primary" />
              </div>
              <div className="space-y-2">
                <h2 className="text-3xl font-bold bg-gradient-to-r from-blue-400 to-purple-500 bg-clip-text text-transparent">
                  Coming Soon
                </h2>
                <p className="text-muted-foreground text-lg">
                  Stay tuned for amazing analytics features!
                </p>
              </div>
              <p className="text-sm text-muted-foreground">
                We're working hard to bring you comprehensive analytics and insights for your social media posts.
              </p>
            </CardContent>
          </Card>
        </div>
      </div>
    );
  }

  // All the analytics content below - set showComingSoon to false to display
  return (
    <div className="max-w-7xl mx-auto space-y-8 animate-fade-in">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h1 className="text-3xl font-bold bg-gradient-to-r from-blue-400 to-purple-500 bg-clip-text text-transparent">
            Analytics Dashboard
          </h1>
          <p className="text-muted-foreground mt-2">
            Track your social media performance and engagement metrics
          </p>
        </div>
        <div className="flex items-center gap-4">
          <Select value={timeRange} onValueChange={setTimeRange}>
            <SelectTrigger className="w-32">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="7d">Last 7 days</SelectItem>
              <SelectItem value="30d">Last 30 days</SelectItem>
              <SelectItem value="90d">Last 90 days</SelectItem>
              <SelectItem value="1y">Last year</SelectItem>
            </SelectContent>
          </Select>
          <Button variant="outline" size="sm">
            <Calendar className="w-4 h-4 mr-2" />
            Export
          </Button>
        </div>
      </div>

      {/* Key Metrics */}
      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-6">
        <Card className="bg-gradient-to-br from-blue-500/10 to-blue-600/5 border-blue-500/20">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Total Posts</CardTitle>
            <BarChart3 className="h-4 w-4 text-blue-500" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-blue-400">{totalPosts}</div>
            <p className="text-xs text-muted-foreground">
              <span className="text-green-500">+12%</span> from last month
            </p>
          </CardContent>
        </Card>

        <Card className="bg-gradient-to-br from-green-500/10 to-green-600/5 border-green-500/20">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Total Engagement</CardTitle>
            <Heart className="h-4 w-4 text-green-500" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-green-400">{totalEngagement.toLocaleString()}</div>
            <p className="text-xs text-muted-foreground">
              <span className="text-green-500">+8%</span> from last month
            </p>
          </CardContent>
        </Card>

        <Card className="bg-gradient-to-br from-purple-500/10 to-purple-600/5 border-purple-500/20">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Total Reach</CardTitle>
            <Eye className="h-4 w-4 text-purple-500" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-purple-400">{totalReach.toLocaleString()}</div>
            <p className="text-xs text-muted-foreground">
              <span className="text-green-500">+15%</span> from last month
            </p>
          </CardContent>
        </Card>

        <Card className="bg-gradient-to-br from-orange-500/10 to-orange-600/5 border-orange-500/20">
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium">Avg. Engagement</CardTitle>
            <Target className="h-4 w-4 text-orange-500" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold text-orange-400">{avgEngagement}</div>
            <p className="text-xs text-muted-foreground">
              <span className="text-green-500">+5%</span> from last month
            </p>
          </CardContent>
        </Card>
      </div>

      {/* Charts Row 1 */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        {/* Platform Performance */}
        <Card className="bg-gradient-glass backdrop-blur-glass border-glass-border">
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <BarChart3 className="w-5 h-5 text-primary" />
              Platform Performance
            </CardTitle>
            <CardDescription>Posts and engagement by platform</CardDescription>
          </CardHeader>
          <CardContent>
            <ResponsiveContainer width="100%" height={300}>
              <BarChart data={platformData}>
                <CartesianGrid strokeDasharray="3 3" stroke="rgba(255,255,255,0.1)" />
                <XAxis dataKey="name" stroke="rgba(255,255,255,0.7)" />
                <YAxis stroke="rgba(255,255,255,0.7)" />
                <Tooltip 
                  contentStyle={{ 
                    backgroundColor: 'rgba(0,0,0,0.8)', 
                    border: '1px solid rgba(255,255,255,0.2)',
                    borderRadius: '8px'
                  }} 
                />
                <Bar dataKey="posts" fill="#3b82f6" radius={[4, 4, 0, 0]} />
                <Bar dataKey="engagement" fill="#10b981" radius={[4, 4, 0, 0]} />
              </BarChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>

        {/* Audience Demographics */}
        <Card className="bg-gradient-glass backdrop-blur-glass border-glass-border">
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <PieChartIcon className="w-5 h-5 text-primary" />
              Audience Demographics
            </CardTitle>
            <CardDescription>Age distribution of your audience</CardDescription>
          </CardHeader>
          <CardContent>
            <ResponsiveContainer width="100%" height={300}>
              <PieChart>
                <Pie
                  data={audienceData}
                  cx="50%"
                  cy="50%"
                  labelLine={false}
                  label={({ name, percent }) => `${name} ${(percent * 100).toFixed(0)}%`}
                  outerRadius={80}
                  fill="#8884d8"
                  dataKey="value"
                >
                  {audienceData.map((entry, index) => (
                    <Cell key={`cell-${index}`} fill={entry.color} />
                  ))}
                </Pie>
                <Tooltip 
                  contentStyle={{ 
                    backgroundColor: 'rgba(0,0,0,0.8)', 
                    border: '1px solid rgba(255,255,255,0.2)',
                    borderRadius: '8px'
                  }} 
                />
              </PieChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>
      </div>

      {/* Charts Row 2 */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        {/* Engagement Trends */}
        <Card className="bg-gradient-glass backdrop-blur-glass border-glass-border">
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <TrendingUp className="w-5 h-5 text-primary" />
              Engagement Trends
            </CardTitle>
            <CardDescription>Monthly engagement metrics</CardDescription>
          </CardHeader>
          <CardContent>
            <ResponsiveContainer width="100%" height={300}>
              <AreaChart data={engagementData}>
                <CartesianGrid strokeDasharray="3 3" stroke="rgba(255,255,255,0.1)" />
                <XAxis dataKey="name" stroke="rgba(255,255,255,0.7)" />
                <YAxis stroke="rgba(255,255,255,0.7)" />
                <Tooltip 
                  contentStyle={{ 
                    backgroundColor: 'rgba(0,0,0,0.8)', 
                    border: '1px solid rgba(255,255,255,0.2)',
                    borderRadius: '8px'
                  }} 
                />
                <Area 
                  type="monotone" 
                  dataKey="likes" 
                  stackId="1" 
                  stroke="#3b82f6" 
                  fill="rgba(59, 130, 246, 0.3)" 
                />
                <Area 
                  type="monotone" 
                  dataKey="comments" 
                  stackId="1" 
                  stroke="#10b981" 
                  fill="rgba(16, 185, 129, 0.3)" 
                />
                <Area 
                  type="monotone" 
                  dataKey="shares" 
                  stackId="1" 
                  stroke="#f59e0b" 
                  fill="rgba(245, 158, 11, 0.3)" 
                />
              </AreaChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>

        {/* Best Posting Times */}
        <Card className="bg-gradient-glass backdrop-blur-glass border-glass-border">
          <CardHeader>
            <CardTitle className="flex items-center gap-2">
              <Zap className="w-5 h-5 text-primary" />
              Best Posting Times
            </CardTitle>
            <CardDescription>Optimal times for maximum engagement</CardDescription>
          </CardHeader>
          <CardContent>
            <ResponsiveContainer width="100%" height={300}>
              <LineChart data={timeData}>
                <CartesianGrid strokeDasharray="3 3" stroke="rgba(255,255,255,0.1)" />
                <XAxis dataKey="time" stroke="rgba(255,255,255,0.7)" />
                <YAxis stroke="rgba(255,255,255,0.7)" />
                <Tooltip 
                  contentStyle={{ 
                    backgroundColor: 'rgba(0,0,0,0.8)', 
                    border: '1px solid rgba(255,255,255,0.2)',
                    borderRadius: '8px'
                  }} 
                />
                <Line 
                  type="monotone" 
                  dataKey="engagement" 
                  stroke="#8b5cf6" 
                  strokeWidth={3}
                  dot={{ fill: '#8b5cf6', strokeWidth: 2, r: 6 }}
                />
              </LineChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>
      </div>

      {/* Top Performing Posts */}
      <Card className="bg-gradient-glass backdrop-blur-glass border-glass-border">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <Target className="w-5 h-5 text-primary" />
            Top Performing Posts
          </CardTitle>
          <CardDescription>Your best performing content this month</CardDescription>
        </CardHeader>
        <CardContent>
          <div className="space-y-4">
            {postPerformanceData.map((post, index) => (
              <div key={index} className="flex items-center justify-between p-4 bg-background/20 rounded-lg border border-border/50">
                <div className="flex items-center gap-4">
                  <div className="w-8 h-8 rounded-full bg-primary/20 flex items-center justify-center text-sm font-bold text-primary">
                    {index + 1}
                  </div>
                  <div>
                    <h4 className="font-medium">{post.name}</h4>
                    <div className="flex items-center gap-2 mt-1">
                      <Badge variant="outline" className="text-xs">
                        {post.platform}
                      </Badge>
                      <span className="text-xs text-muted-foreground">
                        {post.reach.toLocaleString()} reach
                      </span>
                    </div>
                  </div>
                </div>
                <div className="text-right">
                  <div className="text-lg font-bold text-green-400">{post.engagement}%</div>
                  <div className="text-xs text-muted-foreground">engagement</div>
                </div>
              </div>
            ))}
          </div>
        </CardContent>
      </Card>

      {/* Platform Breakdown */}
      <div className="grid grid-cols-1 md:grid-cols-3 gap-6">
        {platformData.map((platform) => (
          <Card key={platform.name} className="bg-gradient-glass backdrop-blur-glass border-glass-border">
            <CardHeader>
              <CardTitle className="flex items-center gap-2">
                <div 
                  className="w-4 h-4 rounded-full" 
                  style={{ backgroundColor: platform.color }}
                />
                {platform.name}
              </CardTitle>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="flex justify-between items-center">
                <span className="text-sm text-muted-foreground">Posts</span>
                <span className="font-bold">{platform.posts}</span>
              </div>
              <div className="flex justify-between items-center">
                <span className="text-sm text-muted-foreground">Engagement</span>
                <span className="font-bold">{platform.engagement.toLocaleString()}</span>
              </div>
              <div className="flex justify-between items-center">
                <span className="text-sm text-muted-foreground">Reach</span>
                <span className="font-bold">{platform.reach.toLocaleString()}</span>
              </div>
              <div className="pt-2 border-t border-border/50">
                <div className="flex justify-between items-center">
                  <span className="text-sm text-muted-foreground">Avg. Engagement</span>
                  <span className="font-bold text-green-400">
                    {Math.round(platform.engagement / platform.posts)}%
                  </span>
                </div>
              </div>
            </CardContent>
          </Card>
        ))}
      </div>
    </div>
  );
}
