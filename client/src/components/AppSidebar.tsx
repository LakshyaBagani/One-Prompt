import { NavLink, useLocation } from "react-router-dom";
import {
  Home,
  PlusCircle,
  History,
  BarChart3,
  Settings,
  Menu,
  X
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
import Logo from "./Logo";
import { PricingSection } from "./PricingSection";
import { getBaseURL } from "@/lib/api";

const navigationItems = [
  { title: "Dashboard", url: "/dashboard", icon: Home },
  { title: "New Post", url: "/dashboard/new", icon: PlusCircle },
  { title: "Post History", url: "/dashboard/history", icon: History },
  { title: "Analytics", url: "/dashboard/analytics", icon: BarChart3 },
  { title: "Settings", url: "/dashboard/settings", icon: Settings },
];

export function AppSidebar() {
  const { state, toggleSidebar } = useSidebar();
  const location = useLocation();
  const currentPath = location.pathname;
  const collapsed = state === "collapsed";

  const handleLinkedInLogin = () => {
    window.location.href = `${getBaseURL()}/access/linkedin/login`;
  }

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
            {collapsed ? <Menu className="h-4 w-4" /> : <X className="h-4 w-4" />}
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
                      {!collapsed && <span className="font-medium">{item.title}</span>}
                    </NavLink>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              ))}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>

        {!collapsed && (
          <div className="mt-auto p-4 space-y-4">
            <div className="bg-gradient-glass backdrop-blur-glass rounded-lg p-4 border border-glass-border">
              <h4 className="font-semibold text-sm mb-2">Connected Platforms</h4>
              <div className="flex space-x-2">
                <div className="w-8 h-8 bg-blue-600 rounded flex items-center justify-center">
                  <button onClick={handleLinkedInLogin} className="text-xs font-bold text-white">Li</button>
                </div>
                <div className="w-8 h-8 bg-black rounded flex items-center justify-center">
                  <span className="text-xs font-bold text-white">X</span>
                </div>
                <div className="w-8 h-8 bg-orange-500 rounded flex items-center justify-center">
                  <span className="text-xs font-bold text-white">R</span>
                </div>
              </div>
            </div>
            
            <div className="bg-gradient-glass backdrop-blur-glass rounded-lg p-4 border border-glass-border">
              <PricingSection variant="compact" showTitle={true} />
            </div>
          </div>
        )}
      </SidebarContent>
    </Sidebar>
  );
}