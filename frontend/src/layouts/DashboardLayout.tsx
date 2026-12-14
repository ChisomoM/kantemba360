import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { Inbox, LayoutDashboard, LogOut, MessageCircle, Package, Settings, ShoppingBag, Users } from "lucide-react";
import { Logo } from "@/components/brand/Logo";
import { useAuth } from "@/lib/context/useAuth";
import { cn } from "@/lib/utils";

const nav = [
  { to: "/dashboard", label: "Overview", icon: LayoutDashboard, ownerOnly: false },
  { to: "/dashboard/orders", label: "Orders", icon: ShoppingBag, ownerOnly: false },
  { to: "/dashboard/inbox", label: "Inbox", icon: Inbox, ownerOnly: false },
  { to: "/dashboard/products", label: "Products", icon: Package, ownerOnly: false },
  { to: "/dashboard/whatsapp", label: "WhatsApp", icon: MessageCircle, ownerOnly: false },
  { to: "/dashboard/team", label: "Team", icon: Users, ownerOnly: false },
  { to: "/dashboard/settings", label: "Settings", icon: Settings, ownerOnly: true },
];

export default function DashboardLayout() {
  const { user, logout } = useAuth();
  const navigate = useNavigate();
  const initials = `${user?.first_name?.[0] ?? ""}${user?.last_name?.[0] ?? ""}`.toUpperCase() || "?";

  async function onLogout() {
    await logout();
    navigate("/login", { replace: true });
  }

  return (
    <div className="min-h-screen md:grid md:grid-cols-[15rem_1fr]">
      <aside className="flex flex-col bg-sidebar p-4 text-sidebar-foreground md:min-h-screen">
        <Logo tone="light" className="px-2 py-3 text-xl" />
        <nav className="mt-4 flex gap-1 overflow-x-auto md:flex-col">
          {nav
            .filter((n) => !n.ownerOnly || user?.role_slug === "owner")
            .map(({ to, label, icon: Icon }) => (
              <NavLink
                key={to}
                to={to}
                end
                className={({ isActive }) =>
                  cn(
                    "flex items-center gap-3 whitespace-nowrap rounded-md px-3 py-2 text-sm font-medium transition-colors",
                    isActive ? "bg-sidebar-primary text-sidebar-primary-foreground" : "hover:bg-sidebar-accent",
                  )
                }
              >
                <Icon className="h-4 w-4" />
                {label}
              </NavLink>
            ))}
        </nav>
        <div className="mt-auto hidden items-center gap-3 border-t border-sidebar-border px-2 pt-4 md:flex">
          <span className="flex h-9 w-9 items-center justify-center rounded-full bg-lime font-display font-bold text-pine">
            {initials}
          </span>
          <div className="min-w-0 flex-1">
            <p className="truncate text-sm font-medium">
              {user?.first_name} {user?.last_name}
            </p>
            <p className="truncate text-xs text-sidebar-foreground/70">{user?.email}</p>
          </div>
          <button onClick={onLogout} className="rounded-md p-2 hover:bg-sidebar-accent" aria-label="Sign out">
            <LogOut className="h-4 w-4" />
          </button>
        </div>
      </aside>
      <main className="p-5 md:p-10">
        <Outlet />
        <button onClick={onLogout} className="mt-10 text-sm font-medium text-lime-deep md:hidden">
          Sign out
        </button>
      </main>
    </div>
  );
}
