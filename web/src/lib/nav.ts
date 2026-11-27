import { Activity, Boxes, KanbanSquare, LayoutDashboard, Settings, Webhook, type LucideIcon } from "lucide-react";

export interface NavItem {
  to: string;
  label: string;
  icon: LucideIcon;
}

/** The full navigation surface, used by the desktop sidebar and the mobile menu. */
export const navItems: NavItem[] = [
  { to: "/dashboard", label: "Dashboard", icon: LayoutDashboard },
  { to: "/projects", label: "Projects", icon: Boxes },
  { to: "/boards", label: "Boards", icon: KanbanSquare },
  { to: "/deploy-tasks", label: "Deployments", icon: Activity },
  { to: "/webhook-events", label: "Webhooks", icon: Webhook },
  { to: "/settings", label: "Settings", icon: Settings }
];

/** Mobile bottom bar: four primary destinations; the rest live behind More. */
export const bottomNavItems: NavItem[] = [
  { to: "/dashboard", label: "Home", icon: LayoutDashboard },
  { to: "/projects", label: "Projects", icon: Boxes },
  { to: "/boards", label: "Boards", icon: KanbanSquare },
  { to: "/deploy-tasks", label: "Deploys", icon: Activity }
];
