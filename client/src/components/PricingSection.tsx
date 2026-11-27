import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Check, Star, Zap, Crown, X } from "lucide-react";

const pricingTiers = [
  {
    name: "V0",
    title: "Starter",
    price: "Free",
    description: "Perfect for getting started",
    icon: <Zap className="w-6 h-6" />,
    popular: false,
    features: [
      { text: "Access to LinkedIn only", included: true },
      { text: "5 posts per month", included: true },
      { text: "Post data save for 3 months", included: true },
      { text: "SEO based post", included: false },
      { text: "SEO based post scheduling", included: false },
      { text: "Automatic posting", included: false },
      { text: "Access to premium model", included: false }
    ],
    buttonText: "Get Started",
    buttonVariant: "outline" as const
  },
  {
    name: "V1",
    title: "Professional",
    price: "Coming Soon",
    description: "For growing creators and teams",
    icon: <Star className="w-6 h-6" />,
    popular: true,
    features: [
      { text: "Access to all platforms (Threads, Reddit, X)", included: true },
      { text: "30 posts per month", included: true },
      { text: "Post data save for 3 months", included: true },
      { text: "SEO based post", included: true },
      { text: "SEO based post scheduling", included: true },
      { text: "Automatic posting", included: false },
      { text: "Access to premium model", included: false }
    ],
    buttonText: "Notify Me",
    buttonVariant: "default" as const
  },
  {
    name: "V3",
    title: "Enterprise",
    price: "Coming Soon",
    description: "For power users and agencies",
    icon: <Crown className="w-6 h-6" />,
    popular: false,
    features: [
      { text: "Access to all platforms (Threads, Reddit, X)", included: true },
      { text: "Unlimited posts", included: true },
      { text: "Post data save for lifetime", included: true },
      { text: "SEO based post", included: true },
      { text: "SEO based post scheduling", included: true },
      { text: "Automatic posting", included: true },
      { text: "Access to premium model", included: true }
    ],
    buttonText: "Contact Sales",
    buttonVariant: "outline" as const
  }
];

interface PricingSectionProps {
  variant?: "full" | "compact";
  showTitle?: boolean;
}

export function PricingSection({ variant = "full", showTitle = true }: PricingSectionProps) {
  if (variant === "compact") {
    return (
      <div className="space-y-4">
        {showTitle && (
          <h3 className="text-lg font-semibold mb-4">Pricing Plans</h3>
        )}
        <div className="space-y-3">
          {pricingTiers.map((tier) => (
            <Card key={tier.name} className={`bg-gradient-card backdrop-blur-glass border-border/50 hover:shadow-glass transition-all duration-300 ${tier.popular ? 'ring-2 ring-primary/20' : ''}`}>
              <CardContent className="p-4">
                <div className="flex items-center justify-between mb-3">
                  <div className="flex items-center gap-2">
                    <div className="text-primary">
                      {tier.icon}
                    </div>
                    <div>
                      <h4 className="font-semibold text-sm">{tier.title}</h4>
                      <p className="text-xs text-muted-foreground">{tier.price}</p>
                    </div>
                  </div>
                  {tier.popular && (
                    <Badge className="bg-gradient-primary/20 text-primary border-primary/20 text-xs">
                      Popular
                    </Badge>
                  )}
                </div>
                <div className="space-y-1">
                  {tier.features.slice(0, 3).map((feature, index) => (
                    <div key={index} className="flex items-center gap-2 text-xs">
                      {feature.included ? (
                        <Check className="w-3 h-3 text-success flex-shrink-0" />
                      ) : (
                        <X className="w-3 h-3 text-muted-foreground flex-shrink-0" />
                      )}
                      <span className={feature.included ? "text-muted-foreground" : "text-muted-foreground/60 line-through"}>{feature.text}</span>
                    </div>
                  ))}
                  {tier.features.length > 3 && (
                    <div className="text-xs text-muted-foreground">
                      +{tier.features.length - 3} more features
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>
          ))}
        </div>
      </div>
    );
  }

  return (
    <section className="py-24">
      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8">
        {showTitle && (
          <div className="text-center mb-16">
            <h2 className="text-3xl lg:text-4xl font-bold mb-4">
              Choose Your Plan
            </h2>
            <p className="text-lg text-muted-foreground max-w-2xl mx-auto">
              Start free and scale as you grow. All plans include our core features with no hidden fees.
            </p>
          </div>
        )}
        
        <div className="grid md:grid-cols-3 gap-8">
          {pricingTiers.map((tier, index) => (
            <Card 
              key={tier.name} 
              className={`bg-gradient-card backdrop-blur-glass border-border/50 hover:shadow-glass transition-all duration-300 hover-scale group relative ${
                tier.popular ? 'ring-2 ring-primary/20 scale-105' : ''
              }`}
              style={{ animationDelay: `${index * 0.1}s` }}
            >
              {tier.popular && (
                <div className="absolute -top-3 left-1/2 transform -translate-x-1/2">
                  <Badge className="bg-gradient-primary text-white border-0 px-4 py-1">
                    Most Popular
                  </Badge>
                </div>
              )}
              
              <CardHeader className="text-center pb-4">
                <div className="flex justify-center mb-4">
                  <div className="p-3 bg-gradient-primary/10 rounded-full text-primary group-hover:scale-110 transition-transform duration-300">
                    {tier.icon}
                  </div>
                </div>
                <CardTitle className="text-xl">{tier.title}</CardTitle>
                <div className="space-y-2">
                  <div className="text-3xl font-bold bg-gradient-primary bg-clip-text text-transparent">
                    {tier.price}
                  </div>
                  <p className="text-sm text-muted-foreground">{tier.description}</p>
                </div>
              </CardHeader>
              
              <CardContent className="space-y-6">
                <div className="space-y-3">
                  {tier.features.map((feature, featureIndex) => (
                    <div key={featureIndex} className="flex items-start gap-3">
                      {feature.included ? (
                        <Check className="w-5 h-5 text-success flex-shrink-0 mt-0.5" />
                      ) : (
                        <X className="w-5 h-5 text-muted-foreground flex-shrink-0 mt-0.5" />
                      )}
                      <span className={`text-sm ${feature.included ? "text-muted-foreground" : "text-muted-foreground/60 line-through"}`}>{feature.text}</span>
                    </div>
                  ))}
                </div>
                
                <Button 
                  className={`w-full ${
                    tier.popular 
                      ? 'bg-gradient-primary hover:shadow-glow' 
                      : 'hover-scale'
                  } transition-all duration-300`}
                  variant={tier.buttonVariant}
                >
                  {tier.buttonText}
                </Button>
              </CardContent>
            </Card>
          ))}
        </div>
      </div>
    </section>
  );
}
