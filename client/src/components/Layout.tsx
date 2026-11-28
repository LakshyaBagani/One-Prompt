import { SidebarProvider, SidebarTrigger } from "@/components/ui/sidebar";
import { useEffect, useState } from "react";
import api, { getBaseURL } from "@/lib/api";
import { Outlet, useNavigate } from "react-router-dom";
import { NavLink, useLocation } from "react-router-dom";
import {
  Home,
  PlusCircle,
  History,
  BarChart3,
  Settings,
  Menu,
  X,
  LogOut,
} from "lucide-react";
import {
  Sidebar,
  SidebarContent,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@/components/ui/sidebar";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/contexts/AuthContext";
import { useToast } from "@/hooks/use-toast";
import Logo from "./Logo";
import { getResponseMessage, getErrorMessage } from "@/lib/apiMessages";
import { PLATFORMS, type Connections, type PlatformId } from "@/lib/platforms";

const navigationItems = [
  { title: "Dashboard", url: "/dashboard", icon: Home },
  { title: "New Post", url: "/dashboard/new", icon: PlusCircle },
  { title: "Post History", url: "/dashboard/history", icon: History },
  { title: "Analytics", url: "/dashboard/analytics", icon: BarChart3 },
  { title: "Settings", url: "/dashboard/settings", icon: Settings },
];

const CONNECTIONS_KEY = "platformConnections";

function AppSidebar({
  connections,
  onDisconnect,
}: {
  connections: Connections | null;
  onDisconnect: (platformId: PlatformId) => void;
}) {
  const { state, toggleSidebar } = useSidebar();
  const { toast } = useToast();
  const location = useLocation();
  const currentPath = location.pathname;
  const collapsed = state === "collapsed";

  // Every provider redirects back to /dashboard?code=...&state=<platform>:<nonce>
  const handleConnect = (platformId: PlatformId) => {
    window.location.href = `${getBaseURL()}/access/${platformId}/login`;
  };

  // The server reports configured=false when it has no OAuth app for a
  // platform; those stay visible but cannot be connected yet.
  const unavailable = PLATFORMS.filter(
    (p) => connections?.[p.id]?.configured === false && connections?.[p.id]?.connected !== true
  );
  const notAvailableYet = (name: string) =>
    toast({ title: "Not available yet", description: `Connecting ${name} isn't available yet. Check back soon.` });

  const isActive = (path: string) => currentPath === path;
  const getNavClasses = (active: boolean) =>
    active
      ? "bg-primary/20 text-primary border-r-2 border-primary"
      : "text-muted-foreground hover:text-foreground hover:bg-muted/50";

  return (
    <Sidebar
      className={`bg-gradient-card border-r border-border/50 backdrop-blur-glass ${
        collapsed ? "w-16" : "w-64"
      } transition-all duration-300`}
      collapsible="icon"
    >
      <div className="p-4 border-b border-border/50">
        <div className="flex items-center justify-between">
          {!collapsed && (
            <div className="flex items-center space-x-2">
              <Logo size="md" />
              <span className="font-bold text-lg bg-gradient-primary bg-clip-text text-transparent">
                OnePrompt
              </span>
            </div>
          )}
          <Button
            variant="ghost"
            size="icon"
            onClick={toggleSidebar}
            className="h-8 w-8 text-muted-foreground hover:text-foreground"
          >
            {collapsed ? (
              <Menu className="h-4 w-4" />
            ) : (
              <X className="h-4 w-4" />
            )}
          </Button>
        </div>
      </div>

      <SidebarContent className="p-2">
        <SidebarGroup>
          <SidebarGroupLabel className={collapsed ? "sr-only" : ""}>
            Navigation
          </SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu className="space-y-1">
              {navigationItems.map((item) => (
                <SidebarMenuItem key={item.title}>
                  <SidebarMenuButton asChild>
                    <NavLink
                      to={item.url}
                      className={`flex items-center space-x-3 px-3 py-2 rounded-lg transition-all duration-200 ${getNavClasses(
                        isActive(item.url)
                      )}`}
                    >
                      <item.icon className="h-5 w-5 flex-shrink-0" />
                      {!collapsed && (
                        <span className="font-medium">{item.title}</span>
                      )}
                    </NavLink>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              ))}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>

        {!collapsed && (
          <div className="mt-auto p-4">
            <div className="bg-gradient-glass backdrop-blur-glass rounded-lg p-4 border border-glass-border">
              <h4 className="font-semibold text-sm mb-2">
                Connected Platforms
              </h4>
              {unavailable.length < PLATFORMS.length && (
                <p className="text-xs text-muted-foreground mb-3">
                  Click a platform to connect it, or a connected one to disconnect it.
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                {PLATFORMS.map((platform) => {
                  const conn = connections?.[platform.id];
                  const connected = conn?.connected === true;
                  const available = connected || conn?.configured !== false;
                  const title = connected
                    ? `${platform.name} connected${conn?.username ? ` as ${conn.username}` : ""}. Click to disconnect.`
                    : available
                    ? `Connect ${platform.name}`
                    : `${platform.name}: not available yet`;
                  return (
                    <button
                      key={platform.id}
                      type="button"
                      onClick={() =>
                        connected
                          ? onDisconnect(platform.id)
                          : available
                          ? handleConnect(platform.id)
                          : notAvailableYet(platform.name)
                      }
                      title={title}
                      aria-label={title}
                      aria-disabled={available ? undefined : true}
                      data-platform={platform.id}
                      data-connected={connected ? "true" : "false"}
                      data-available={available ? "true" : "false"}
                      className={`relative w-8 h-8 rounded flex items-center justify-center text-xs font-bold ${platform.color} ${platform.textColor} ${
                        connected
                          ? "hover:opacity-80 transition-opacity"
                          : available
                          ? "opacity-50 hover:opacity-100 transition-opacity"
                          : "opacity-25 grayscale cursor-not-allowed"
                      }`}
                    >
                      {platform.short}
                      {connected && (
                        <span className="absolute -top-1 -right-1 w-2.5 h-2.5 rounded-full bg-success border border-background" />
                      )}
                    </button>
                  );
                })}
              </div>
              {unavailable.length > 0 && (
                <p className="text-xs text-muted-foreground mt-3" data-testid="platforms-unavailable">
                  {unavailable.length === PLATFORMS.length
                    ? "Connecting platforms isn't available yet."
                    : `Not available yet: ${unavailable.map((p) => p.name).join(", ")}.`}
                </p>
              )}
            </div>
          </div>
        )}
      </SidebarContent>
    </Sidebar>
  );
}

export function Layout() {
  const { signOut, user } = useAuth();
  const { toast } = useToast();
  const navigate = useNavigate();
  const [connections, setConnections] = useState<Connections | null>(null);

  const handleSignOut = async () => {
    try {
      const message = await signOut();
      toast({
        title: "Signed out",
        description: message,
      });
      // Navigate to landing page after logout
      navigate("/", { replace: true });
    } catch (error: any) {
      const errorMessage =
        error?.message || "Failed to sign out. Please try again.";
      toast({
        title: "Error",
        description: errorMessage,
        variant: "destructive",
      });
    }
  };

  const refreshConnections = async () => {
    try {
      const response = await api.get("/access/general/connections");
      const next: Connections | null = response.data?.connections ?? null;
      if (next) {
        localStorage.setItem(CONNECTIONS_KEY, JSON.stringify(next));
        setConnections(next);
      }
    } catch (error: any) {
      // 401 = not logged in yet; anything else is worth surfacing.
      if (error?.response?.status !== 401) {
        toast({
          title: "Connection Status Error",
          description: getErrorMessage(error, "Unable to fetch platform connection status."),
          variant: "destructive",
        });
      }
    }
  };

  const disconnectPlatform = async (platformId: PlatformId) => {
    const platform = PLATFORMS.find((p) => p.id === platformId);
    if (!platform || !window.confirm(`Disconnect ${platform.name}? Scheduled posts for it will fail until you reconnect.`)) return;
    try {
      const res = await api.delete(`/access/${platformId}/disconnect`);
      toast({ title: `${platform.name} Disconnected`, description: getResponseMessage(res, `${platform.name} disconnected.`) });
    } catch (err) {
      toast({
        title: `Could not disconnect ${platform.name}`,
        description: getErrorMessage(err, "Please try again."),
        variant: "destructive",
      });
    } finally {
      await refreshConnections();
    }
  };

  // OAuth callback: the `state` prefix tells us which provider sent the code.
  useEffect(() => {
    const finishOAuth = async () => {
      const urlParams = new URLSearchParams(window.location.search);
      const code = urlParams.get("code");
      const state = urlParams.get("state") ?? "";
      const oauthError = urlParams.get("error_description") || urlParams.get("error");

      if (oauthError) {
        const notConfigured = urlParams.get("error") === "not_configured";
        toast({
          title: notConfigured ? "Not available yet" : "Authorization Cancelled",
          description: oauthError,
          variant: notConfigured ? undefined : "destructive",
        });
        navigate("/dashboard", { replace: true });
        return;
      }
      if (!code) return;

      // Older LinkedIn flows sent an unprefixed state — treat those as LinkedIn.
      const platformId = (state.includes(":") ? state.split(":")[0] : "linkedin") as PlatformId;
      const platform = PLATFORMS.find((p) => p.id === platformId);
      if (!platform) {
        toast({ title: "Unknown Provider", description: `Unrecognised OAuth state "${state}".`, variant: "destructive" });
        navigate("/dashboard", { replace: true });
        return;
      }

      try {
        // The state goes back too: the server checks its signature, and X's
        // PKCE verifier is derived from it.
        const params = state.includes(":") ? { code, state } : { code };
        const res = await api.get(`/access/${platformId}/token`, { params });

        // LinkedIn needs a second call to resolve the member URN before posting works.
        if (platformId === "linkedin") {
          const accessToken = res.data?.response?.access_token;
          if (!accessToken) throw new Error("Failed to get LinkedIn access token. Please try again.");
          await api.post("/access/linkedin/info", { accessToken });
        }

        toast({
          title: `${platform.name} Connected`,
          description: getResponseMessage(res, `${platform.name} account connected successfully.`),
        });
        await refreshConnections();
      } catch (err) {
        console.error(`${platform.name} OAuth error:`, err);
        toast({
          title: `${platform.name} Connection Failed`,
          description: getErrorMessage(err, `Failed to complete ${platform.name} authentication.`),
          variant: "destructive",
        });
      } finally {
        navigate("/dashboard", { replace: true });
      }
    };

    finishOAuth();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Load cached status immediately, then refresh from the API.
  useEffect(() => {
    if (!user) return;
    const cached = localStorage.getItem(CONNECTIONS_KEY);
    if (cached) {
      try {
        setConnections(JSON.parse(cached));
      } catch {
        // ignore corrupt cache
      }
    }
    refreshConnections();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [user]);

  return (
    <SidebarProvider>
      <div className="min-h-screen flex w-full bg-gradient-background">
        <AppSidebar connections={connections} onDisconnect={disconnectPlatform} />
        <main className="flex-1 overflow-auto">
          <div className="sticky top-0 z-10 bg-background/80 backdrop-blur-md border-b border-border/50">
            <div className="flex items-center justify-between h-16 px-6">
              <SidebarTrigger className="lg:hidden" />
              <div className="flex items-center space-x-4">
                <div className="hidden md:flex items-center space-x-2 text-sm text-muted-foreground">
                  <div className="w-2 h-2 bg-success rounded-full animate-glow-pulse"></div>
                  <span>All systems operational</span>
                </div>
                <div className="flex items-center space-x-2">
                  <span className="text-sm text-muted-foreground">
                    {user?.email}
                  </span>
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={handleSignOut}
                    className="text-muted-foreground hover:text-foreground"
                  >
                    <LogOut className="w-4 h-4" />
                  </Button>
                </div>
              </div>
            </div>
          </div>
          <div className="p-6">
            <Outlet />
          </div>
        </main>
      </div>
    </SidebarProvider>
  );
}
