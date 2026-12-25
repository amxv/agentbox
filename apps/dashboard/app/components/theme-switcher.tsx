"use client";

import { LaptopIcon, MoonIcon, SunIcon } from "lucide-react";
import { useEffect, useSyncExternalStore } from "react";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

const STORAGE_KEY = "agentbox_theme";
const THEME_CHANGE_EVENT = "agentbox-theme-change";
type ThemeMode = "system" | "light" | "dark";
type ResolvedTheme = "light" | "dark";

function isThemeMode(value: string | null): value is ThemeMode {
  return value === "system" || value === "light" || value === "dark";
}

function readStoredTheme(): ThemeMode {
  if (typeof window === "undefined") return "system";
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    return isThemeMode(stored) ? stored : "system";
  } catch {
    return "system";
  }
}

function prefersDark(): boolean {
  return typeof window !== "undefined" && window.matchMedia("(prefers-color-scheme: dark)").matches;
}

function resolveTheme(mode: ThemeMode): ResolvedTheme {
  return mode === "system" ? (prefersDark() ? "dark" : "light") : mode;
}

/** Tailwind's `dark` variant and the shared tokens key off this class. Keep in sync with the pre-paint script in `app/layout.tsx`. */
function applyTheme(mode: ThemeMode, resolved = resolveTheme(mode)): ResolvedTheme {
  document.documentElement.classList.toggle("dark", resolved === "dark");
  return resolved;
}

function subscribeThemePreference(onStoreChange: () => void) {
  const onStorage = (event: StorageEvent) => {
    if (event.key === STORAGE_KEY) onStoreChange();
  };
  window.addEventListener("storage", onStorage);
  window.addEventListener(THEME_CHANGE_EVENT, onStoreChange);
  return () => {
    window.removeEventListener("storage", onStorage);
    window.removeEventListener(THEME_CHANGE_EVENT, onStoreChange);
  };
}

function subscribeSystemTheme(onStoreChange: () => void) {
  const media = window.matchMedia("(prefers-color-scheme: dark)");
  media.addEventListener("change", onStoreChange);
  return () => media.removeEventListener("change", onStoreChange);
}

/** A quiet control: no frame, the active mode is simply inked in. */
const itemClass = "size-[30px] min-w-[30px] p-0 touch:size-11 touch:min-w-11 text-faint hover:text-foreground [&_svg:not([class*='size-'])]:size-3.5";

export function ThemeSwitcher({ compact = false }: { compact?: boolean }) {
  const mode = useSyncExternalStore<ThemeMode>(
    subscribeThemePreference,
    readStoredTheme,
    (): ThemeMode => "system"
  );
  const systemPrefersDark = useSyncExternalStore<boolean>(
    subscribeSystemTheme,
    prefersDark,
    () => false
  );
  const resolvedTheme: ResolvedTheme = mode === "system"
    ? (systemPrefersDark ? "dark" : "light")
    : mode;

  useEffect(() => {
    applyTheme(mode, resolvedTheme);
  }, [mode, resolvedTheme]);

  function selectMode(nextMode: ThemeMode) {
    try {
      window.localStorage.setItem(STORAGE_KEY, nextMode);
    } catch {
      // The theme still applies for this page even when storage is unavailable.
    }
    applyTheme(nextMode);
    window.dispatchEvent(new CustomEvent(THEME_CHANGE_EVENT, { detail: { mode: nextMode } }));
  }

  return (
    <ToggleGroup
      className="gap-0.5"
      aria-label="Color theme"
      value={[mode]}
      size="sm"
      spacing={0.5}
      onValueChange={(value) => {
        const nextMode = value[0];
        if (isThemeMode(nextMode)) selectMode(nextMode);
      }}
    >
      <ToggleGroupItem
        className={itemClass}
        value="system"
        aria-label="Use system theme"
        title="System theme"
      >
        <LaptopIcon />
        {!compact ? <span className="sr-only">System</span> : null}
      </ToggleGroupItem>
      <ToggleGroupItem
        className={itemClass}
        value="light"
        aria-label="Use light theme"
        title="Light theme"
      >
        <SunIcon />
        {!compact ? <span className="sr-only">Light</span> : null}
      </ToggleGroupItem>
      <ToggleGroupItem
        className={itemClass}
        value="dark"
        aria-label="Use dark theme"
        title="Dark theme"
      >
        <MoonIcon />
        {!compact ? <span className="sr-only">Dark</span> : null}
      </ToggleGroupItem>
    </ToggleGroup>
  );
}
