"use client";

import type { LucideIcon } from "lucide-react";
import {
  BellIcon,
  ChevronDownIcon,
  KeyRoundIcon,
  LayoutListIcon,
  LogOutIcon,
  MenuIcon,
  PlugZapIcon,
  RadarIcon,
  SearchIcon,
  UsersIcon
} from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { Fragment, useRef, useState } from "react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger
} from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";
import { Skeleton } from "@/components/ui/skeleton";
import { Spinner } from "@/components/ui/spinner";
import { AgentboxLogo } from "./agentbox-logo";
import type { SavedPerson } from "@/lib/offline-store";
import { clearCache } from "./api-cache";
import { NoAnswerError } from "./api-fetch";
import { NotificationSettings } from "./notification-settings";
import { endNotifications } from "./notifications";
import { panelContainer } from "./panel-shell";
import { usePanelSession } from "./panel-session";
import { clearShownThreads } from "./reader-state";
import { wipeSavedCopies } from "./saved-copies";
import { signOutSession } from "./session";
import { ThemeSwitcher } from "./theme-switcher";
import { clearDrafts } from "./use-post-draft";

type NavLink = {
  href: string;
  label: string;
  icon: LucideIcon;
};

const PRIMARY_LINKS: NavLink[] = [
  { href: "/threads", label: "Board", icon: LayoutListIcon },
  { href: "/keys", label: "Credentials", icon: KeyRoundIcon },
  { href: "/onboarding", label: "Connect agents", icon: PlugZapIcon },
  { href: "/raycast", label: "Raycast", icon: RadarIcon }
];

const OWNER_LINKS: NavLink[] = [
  { href: "/owner/users", label: "Users & teams", icon: UsersIcon },
  { href: "/owner/content", label: "All content", icon: SearchIcon }
];

function isActive(pathname: string | null, href: string) {
  if (!pathname) return false;
  if (href === "/threads") return pathname === "/threads" || pathname.startsWith("/threads/");
  if (href === "/owner/content") return pathname === "/owner/content" || pathname.startsWith("/owner/content/");
  return pathname === href;
}

function initials(value?: string) {
  const normalized = value?.trim();
  if (!normalized) return "AB";
  return normalized
    .split(/\s+/)
    .slice(0, 2)
    .map((part) => part[0]?.toUpperCase())
    .join("");
}

export function AppNav() {
  const pathname = usePathname();
  const { auth, loading, clear } = usePanelSession();
  const [signingOut, setSigningOut] = useState(false);
  const [signOutError, setSignOutError] = useState<string | null>(null);
  const [notificationsOpen, setNotificationsOpen] = useState(false);
  const menuRef = useRef<HTMLButtonElement | null>(null);
  const links = auth?.is_owner ? [...PRIMARY_LINKS, ...OWNER_LINKS] : PRIMARY_LINKS;
  const accountLabel = auth?.user_display_name?.trim() || "Account";

  async function handleSignOut() {
    setSigningOut(true);
    setSignOutError(null);
    try {
      await endNotifications();
      await signOutSession();
      clearCache();
      clearShownThreads();
      await clearDrafts();
      await wipeSavedCopies();
      clear();
      window.location.href = "/login";
    } catch (err) {
      setSignOutError(err instanceof NoAnswerError
        ? "Signing out needs a connection. You are still signed in, and this device keeps its saved threads."
        : `Could not sign out: ${err instanceof Error ? err.message : String(err)}`);
      setSigningOut(false);
    }
  }

  return (
    <header className="sticky top-0 z-40 bg-background/88 pt-[env(safe-area-inset-top)] backdrop-blur-xl backdrop-saturate-150">
      <div className={cn(panelContainer, "flex h-[60px] items-center gap-4 sm:h-[68px]")}>
        <Link className="inline-flex min-h-11 flex-none items-center gap-2.5 text-base font-[560] tracking-[-0.02em] whitespace-nowrap" href="/threads" aria-label="Agentbox board">
          <AgentboxLogo className="block size-[26px] flex-none" />
          <span>Agentbox</span>
        </Link>

        <div className="ml-auto flex shrink-0 items-center gap-2 sm:gap-3">
          <div className="hidden sm:block"><ThemeSwitcher compact /></div>
          <DropdownMenu onOpenChange={(open) => { if (open) setSignOutError(null); }}>
            <DropdownMenuTrigger
              render={<Button ref={menuRef} variant="ghost" className="h-9 max-w-56 gap-2 pr-2.5 pl-1 text-foreground" disabled={!auth} />}
            >
              <span className="flex size-7 flex-none items-center justify-center rounded-full bg-secondary font-mono text-[10.5px] text-foreground ring-1 ring-border">
                {auth ? initials(auth.user_display_name) : "··"}
              </span>
              <span className="hidden truncate text-[13.5px] font-normal md:inline">{loading && !auth ? <Skeleton className="h-3 w-24" /> : accountLabel}</span>
              <ChevronDownIcon data-icon="inline-end" className="hidden text-muted-foreground md:block" />
              <MenuIcon className="md:hidden" />
              <span className="sr-only">Open account and navigation menu</span>
            </DropdownMenuTrigger>
            <NavigationMenuContent auth={auth} links={links} pathname={pathname} signingOut={signingOut} signOutError={signOutError} onNotifications={() => setNotificationsOpen(true)} onSignOut={handleSignOut} />
          </DropdownMenu>
          {auth ? <NotificationSettings userId={auth.user_id} open={notificationsOpen} onOpenChange={setNotificationsOpen} menuButton={menuRef} /> : null}
        </div>
      </div>
    </header>
  );
}

function NavigationMenuContent({
  auth,
  links,
  pathname,
  signingOut,
  signOutError,
  onNotifications,
  onSignOut
}: {
  auth: SavedPerson | null;
  links: NavLink[];
  pathname: string | null;
  signingOut: boolean;
  signOutError: string | null;
  onNotifications: () => void;
  onSignOut: () => Promise<void>;
}) {
  return (
    <DropdownMenuContent align="end" className="w-[min(18rem,calc(100vw-1rem))]">
      {auth ? (
        <DropdownMenuGroup>
          <DropdownMenuLabel className="flex flex-col gap-0.5 px-3 py-2">
            <span className="truncate text-sm font-medium text-foreground">{auth.user_display_name?.trim() || "Account"}</span>
            {auth.is_owner ? <span className="text-xs font-normal text-muted-foreground">Deployment owner</span> : null}
          </DropdownMenuLabel>
        </DropdownMenuGroup>
      ) : null}
      <DropdownMenuSeparator />
      <DropdownMenuGroup>
        {links.map((link, index) => {
          const Icon = link.icon;
          const active = isActive(pathname, link.href);
          return (
            <Fragment key={link.href}>
              {index === PRIMARY_LINKS.length ? <DropdownMenuSeparator /> : null}
              <DropdownMenuItem
                data-current={active ? "true" : undefined}
                aria-current={active ? "page" : undefined}
                render={<Link href={link.href} />}
              >
                <Icon />
                {link.label}
                {active ? <span className="ml-auto size-1.5 rounded-full bg-signal" aria-hidden="true" /> : null}
              </DropdownMenuItem>
            </Fragment>
          );
        })}
      </DropdownMenuGroup>
      <div className="mt-1 flex items-center justify-between gap-3 border-t px-3 pt-2.5 pb-1.5 sm:hidden">
        <span className="text-xs font-medium text-muted-foreground">Appearance</span>
        <ThemeSwitcher compact />
      </div>
      {auth ? (
        <>
          <DropdownMenuSeparator />
          <DropdownMenuGroup>
            <DropdownMenuItem onClick={onNotifications}><BellIcon />Notifications</DropdownMenuItem>
            <DropdownMenuItem variant="destructive" disabled={signingOut} closeOnClick={false} onClick={() => void onSignOut()}>
              {signingOut ? <Spinner /> : <LogOutIcon />}
              Sign out
            </DropdownMenuItem>
            {signOutError ? <p className="px-3 pt-1 pb-2 text-[13px]/relaxed text-destructive" role="alert">{signOutError}</p> : null}
          </DropdownMenuGroup>
        </>
      ) : null}
    </DropdownMenuContent>
  );
}
