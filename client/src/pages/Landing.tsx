import { useEffect } from "react";
import { useNavigate } from "react-router-dom";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { 
  ArrowRight, 
  Zap, 
  Target, 
  Calendar, 
  BarChart3, 
  Users, 
  CheckCircle2,
  Star,
  TrendingUp,
  Sparkles
} from "lucide-react";
import { Link } from "react-router-dom";
import Logo from "@/components/Logo";
import { PricingSection } from "@/components/PricingSection";
import { useAuth } from "@/contexts/AuthContext";

const features = [
  {
    icon: <Zap className="w-6 h-6" />,
    title: "AI-Powered Content",
    description: "Transform a single prompt into platform-optimized posts across LinkedIn, X, and Reddit"
  },
  {
    icon: <Target className="w-6 h-6" />,
    title: "Multi-Platform Publishing",
    description: "Reach your audience everywhere with one click, tailored for each platform's unique format"
  },
  {
    icon: <Calendar className="w-6 h-6" />,
    title: "Smart Scheduling",
    description: "Schedule posts at optimal times for maximum engagement across all platforms"
  },
  {
    icon: <BarChart3 className="w-6 h-6" />,
    title: "Analytics & Insights",
    description: "Track performance, engagement, and growth across all your social media accounts"
  }
];

const testimonials = [
  {
    name: "Sarah Chen",
    role: "Content Creator",
    avatar: "SC",
    content: "OnePrompt cut my content creation time by 80%. I can now focus on strategy instead of formatting.",
    rating: 5
  },
  {
    name: "Marcus Rodriguez",
    role: "Solo Entrepreneur",
    avatar: "MR", 
    content: "Finally, a tool that understands each platform's nuances. My engagement rates have tripled!",
    rating: 5
  },
  {
    name: "Team Alpha",
    role: "Marketing Agency",
    avatar: "TA",
    content: "Managing 50+ client accounts became effortless. OnePrompt is a game-changer for agencies.",
    rating: 5
  }
];

const stats = [
  { value: "10M+", label: "Posts Generated" },
  { value: "50K+", label: "Active Users" },
  { value: "3.2x", label: "Avg. Engagement Boost" },
  { value: "80%", label: "Time Saved" }
];

export default function Landing() {
  const { user, loading } = useAuth();
  const navigate = useNavigate();

  // Redirect authenticated users to dashboard
  useEffect(() => {
    if (!loading && user) {
      navigate('/dashboard', { replace: true });
    }
  }, [user, loading, navigate]);

  // Show loading state while checking authentication
  if (loading) {
    return (
      <div className="min-h-screen bg-background flex items-center justify-center">
        <div className="text-center">
          <Logo size="lg" />
          <p className="text-muted-foreground mt-4">Loading...</p>
        </div>
      </div>
    );
  }

  // Don't render landing page if user is authenticated (will redirect)
  if (user) {
    return null;
  }

  return (
    <div className="min-h-screen bg-background">
      {/* Navigation */}
      <nav className="border-b border-border/50 backdrop-blur-glass">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
          <div className="flex justify-between items-center h-16">
            <div className="flex items-center gap-2">
              <Logo size="md" />
              <span className="text-xl font-bold">OnePrompt</span>
            </div>
            <div className="flex items-center gap-4">
              <Button variant="ghost" asChild>
                <Link to="/login">Sign In</Link>
              </Button>
              <Button asChild className="bg-gradient-primary hover:shadow-glow transition-all duration-300">
                <Link to="/signup">Get Started</Link>
              </Button>
            </div>
          </div>
        </div>
      </nav>

      {/* Hero Section */}
      <section className="relative overflow-hidden">
        <div className="absolute inset-0 bg-gradient-mesh opacity-30"></div>
        <div className="relative max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-24 lg:py-32">
          <div className="text-center space-y-8 animate-fade-in">
            <Badge className="bg-gradient-primary/20 text-primary border-primary/20 px-4 py-2">
              <Sparkles className="w-4 h-4 mr-2" />
              AI-Powered Social Media Automation
            </Badge>
            
            <h1 className="text-4xl sm:text-6xl lg:text-7xl font-bold leading-tight">
              One Prompt,
              <span className="bg-gradient-primary bg-clip-text text-transparent"> Every Platform</span>
            </h1>
            
            <p className="text-lg sm:text-xl text-muted-foreground max-w-3xl mx-auto leading-relaxed">
              Transform your ideas into platform-optimized content across LinkedIn, X, and Reddit. 
              Built for solo operators and teams who want to scale their social presence effortlessly.
            </p>
            
            <div className="flex flex-col sm:flex-row gap-4 justify-center items-center">
              <Button asChild size="lg" className="bg-gradient-primary hover:shadow-glow transition-all duration-300 text-lg px-8">
                <Link to="/signup">
                  Start Creating
                  <ArrowRight className="w-5 h-5 ml-2" />
                </Link>
              </Button>
              <Button variant="outline" size="lg" className="text-lg px-8 hover-scale">
                Watch Demo
              </Button>
            </div>
          </div>
        </div>
      </section>

      {/* Stats Section */}
      <section className="py-16 border-y border-border/50">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
          <div className="grid grid-cols-2 lg:grid-cols-4 gap-8">
            {stats.map((stat, index) => (
              <div key={index} className="text-center animate-fade-in" style={{ animationDelay: `${index * 0.1}s` }}>
                <div className="text-3xl lg:text-4xl font-bold bg-gradient-primary bg-clip-text text-transparent">
                  {stat.value}
                </div>
                <div className="text-sm text-muted-foreground mt-2">{stat.label}</div>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* Features Section */}
      <section className="py-24">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
          <div className="text-center mb-16">
            <h2 className="text-3xl lg:text-4xl font-bold mb-4">
              Everything you need to dominate social media
            </h2>
            <p className="text-lg text-muted-foreground max-w-2xl mx-auto">
              From content creation to analytics, OnePrompt handles the complexity so you can focus on what matters most.
            </p>
          </div>
          
          <div className="grid md:grid-cols-2 lg:grid-cols-4 gap-6">
            {features.map((feature, index) => (
              <Card key={index} className="bg-gradient-card backdrop-blur-glass border-border/50 hover:shadow-glass transition-all duration-300 hover-scale group" style={{ animationDelay: `${index * 0.1}s` }}>
                <CardContent className="p-6">
                  <div className="text-primary mb-4 group-hover:scale-110 transition-transform duration-300">
                    {feature.icon}
                  </div>
                  <h3 className="text-lg font-semibold mb-2">{feature.title}</h3>
                  <p className="text-muted-foreground text-sm leading-relaxed">{feature.description}</p>
                </CardContent>
              </Card>
            ))}
          </div>
        </div>
      </section>

      {/* Testimonials Section */}
      <section className="py-24 bg-gradient-subtle">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
          <div className="text-center mb-16">
            <h2 className="text-3xl lg:text-4xl font-bold mb-4">
              Loved by creators and teams worldwide
            </h2>
            <p className="text-lg text-muted-foreground">
              See how OnePrompt is transforming social media workflows
            </p>
          </div>
          
          <div className="grid md:grid-cols-3 gap-8">
            {testimonials.map((testimonial, index) => (
              <Card key={index} className="bg-gradient-card backdrop-blur-glass border-border/50 hover:shadow-glass transition-all duration-300" style={{ animationDelay: `${index * 0.1}s` }}>
                <CardContent className="p-6">
                  <div className="flex items-center gap-1 mb-4">
                    {[...Array(testimonial.rating)].map((_, i) => (
                      <Star key={i} className="w-4 h-4 fill-warning text-warning" />
                    ))}
                  </div>
                  <p className="text-muted-foreground mb-6 italic">"{testimonial.content}"</p>
                  <div className="flex items-center gap-3">
                    <div className="w-10 h-10 bg-gradient-primary rounded-full flex items-center justify-center text-white font-semibold text-sm">
                      {testimonial.avatar}
                    </div>
                    <div>
                      <div className="font-semibold">{testimonial.name}</div>
                      <div className="text-sm text-muted-foreground">{testimonial.role}</div>
                    </div>
                  </div>
                </CardContent>
              </Card>
            ))}
          </div>
        </div>
      </section>

      {/* Pricing Section */}
      <PricingSection variant="full" showTitle={true} />

      {/* CTA Section */}
      <section className="py-24">
        <div className="max-w-4xl mx-auto px-4 sm:px-6 lg:px-8 text-center">
          <Card className="bg-gradient-card backdrop-blur-glass border-border/50 p-12">
            <div className="space-y-6">
              <TrendingUp className="w-16 h-16 mx-auto text-primary" />
              <h2 className="text-3xl lg:text-4xl font-bold">
                Ready to 10x your social media presence?
              </h2>
              <p className="text-lg text-muted-foreground max-w-2xl mx-auto">
                Join thousands of creators and teams who've transformed their social media strategy with OnePrompt.
              </p>
              <div className="flex flex-col sm:flex-row gap-4 justify-center items-center">
                <Button asChild size="lg" className="bg-gradient-primary hover:shadow-glow transition-all duration-300 text-lg px-8">
                  <Link to="/signup">
                    Start Your Journey
                    <ArrowRight className="w-5 h-5 ml-2" />
                  </Link>
                </Button>
                <div className="flex items-center gap-2 text-sm text-muted-foreground">
                  <CheckCircle2 className="w-4 h-4 text-success" />
                  <span>No credit card required</span>
                </div>
              </div>
            </div>
          </Card>
        </div>
      </section>

      {/* Footer */}
      <footer className="border-t border-border/50 py-12">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
          <div className="flex flex-col md:flex-row justify-between items-center gap-6">
            <div className="flex items-center gap-2">
              <Logo size="md" />
              <span className="text-xl font-bold">OnePrompt</span>
            </div>
            <div className="text-sm text-muted-foreground">
              © 2024 OnePrompt. All rights reserved.
            </div>
          </div>
        </div>
      </footer>
    </div>
  );
}