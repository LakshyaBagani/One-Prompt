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

const navigationItems = [
  { title: "Dashboard", url: "/dashboard", icon: Home },
  { title: "New Post", url: "/dashboard/new", icon: PlusCircle },
  { title: "Post History", url: "/dashboard/history", icon: History },
  { title: "Analytics", url: "/dashboard/analytics", icon: BarChart3 },
  { title: "Settings", url: "/dashboard/settings", icon: Settings },
];

function AppSidebar({ linkedInStatus }: { linkedInStatus: boolean | null }) {
  const { state, toggleSidebar } = useSidebar();
  const location = useLocation();
  const currentPath = location.pathname;
  const collapsed = state === "collapsed";
  const { toast } = useToast();

  const handleLinkedInLogin = async () => {
    window.location.href = 'http://localhost:3000/access/linkedin/login'
  };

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
              <div className="flex flex-col space-y-1">
                {linkedInStatus === false && (
                  <div className="text-xs text-destructive font-medium">
                    Expired
                  </div>
                )}
                <div className="flex space-x-2">
                  <button
                    type="button"
                    onClick={handleLinkedInLogin}
                    disabled={linkedInStatus === true}
                    className={`w-8 h-8 rounded flex items-center justify-center text-xs font-bold text-white ${
                      linkedInStatus === true
                        ? 'bg-blue-400 cursor-not-allowed opacity-60'
                        : 'bg-blue-600 hover:bg-blue-700'
                    }`}
                    title={linkedInStatus === true ? "LinkedIn Already Connected" : "Connect LinkedIn"}
                  >
                    Li
                  </button>
                  <div className="w-8 h-8 bg-black rounded flex items-center justify-center">
                    <span className="text-xs font-bold text-white">X</span>
                  </div>
                  <div className="w-8 h-8 bg-orange-500 rounded flex items-center justify-center">
                    <span className="text-xs font-bold text-white">R</span>
                  </div>
                </div>
              </div>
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
  const [linkedInStatus, setLinkedInStatus] = useState<boolean | null>(null);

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


  useEffect(() => {
    const fetchToken = async () => {
      const urlParams = new URLSearchParams(window.location.search);
      const code = urlParams.get("code");

      console.log("code", code);

      if (code) {
        try {
          const res = await api.get(
            `/access/linkedin/token`,
            {
              params: { code },
            }
          );
          console.log("res", res);
          const tokenMessage = getResponseMessage(
            res,
            "LinkedIn authorization successful."
          );
          toast({
            title: "LinkedIn Authorized",
            description: tokenMessage,
          });
          const accessToken = res.data?.response?.access_token;

          if (accessToken) {
            
            try {
              const userInfoRes = await api.post(
                "/access/linkedin/info",
                { accessToken }
              );
              console.log("userInfoRes", userInfoRes.data);
              const infoMessage = getResponseMessage(
                userInfoRes,
                "LinkedIn account connected successfully."
              );
              toast({
                title: "LinkedIn Connected",
                description: infoMessage,
              });

              navigate("/dashboard", { replace: true });
            } catch (userInfoErr) {
              console.error("Error object:", userInfoErr);
              const errorMessage = getErrorMessage(
                userInfoErr,
                "Failed to retrieve LinkedIn profile."
              );
              toast({
                title: "LinkedIn Sync Failed",
                description: errorMessage,
                variant: "destructive",
              });
            }
          } else {
            toast({
              title: "Authentication Failed",
              description:
                "Failed to get LinkedIn access token. Please try again.",
              variant: "destructive",
            });
          }
        } catch (err) {
          console.error("Error fetching token:", err);
          const errorMessage = getErrorMessage(
            err,
            "Failed to complete LinkedIn authentication."
          );
          toast({
            title: "LinkedIn Authentication Error",
            description: errorMessage,
            variant: "destructive",
          });
        }
      }
    };

    fetchToken();
  }, []);

  // Check LinkedIn status on every reload and store in localStorage
  useEffect(() => {
    const checkLinkedInStatus = async () => {
      try {
        const response = await api.get('/access/linkedin/status');
        // Response format: { success: true, status: true/false }
        const status = response.data?.status ?? null;
        console.log("status", status);
        
        // Store status in localStorage
        if (status !== null) {
          localStorage.setItem('linkedInStatus', JSON.stringify(status));
        }
        
        // Update state
        setLinkedInStatus(status);
      } catch (error: any) {
        // Handle errors gracefully
        // 404 = User not found (no LinkedIn connection)
        // 401 = Unauthorized (but we don't want to log out user)
        // Other errors = Set status to null (unknown)
        let status = null;
        if (error?.response?.status === 404) {
          status = null; // No LinkedIn connection
        } else {
          status = null; // Unknown status
        }
        
        // Store status in localStorage even if it's null
        localStorage.setItem('linkedInStatus', JSON.stringify(status));
        setLinkedInStatus(status);

        if (error?.response?.status !== 404) {
          const errorMessage = getErrorMessage(
            error,
            "Unable to fetch LinkedIn connection status."
          );
          toast({
            title: "LinkedIn Status Error",
            description: errorMessage,
            variant: "destructive",
          });
        }
      }
    };

    // Only check if user is authenticated
    if (user) {
      // Load previous status from localStorage first (for immediate display)
      const storedStatus = localStorage.getItem('linkedInStatus');
      if (storedStatus !== null) {
        try {
          const parsedStatus = JSON.parse(storedStatus);
          setLinkedInStatus(parsedStatus);
        } catch (e) {
          // If parsing fails, ignore and check fresh
        }
      }
      
      // Then check fresh status from API and update
      checkLinkedInStatus();
    }
  }, [user]);

  return (
    <SidebarProvider>
      <div className="min-h-screen flex w-full bg-gradient-background">
        <AppSidebar linkedInStatus={linkedInStatus} />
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
