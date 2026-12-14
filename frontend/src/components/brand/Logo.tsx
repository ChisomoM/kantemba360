import { cn } from "@/lib/utils";

/** KaNtemba360 wordmark. `tone="light"` for pine backgrounds. */
export function Logo({ tone = "dark", className }: { tone?: "dark" | "light"; className?: string }) {
  return (
    <span
      className={cn(
        "font-display text-2xl font-extrabold tracking-tight",
        tone === "light" ? "text-background" : "text-pine",
        className,
      )}
    >
      Ka<span className={tone === "light" ? "text-lime" : "text-lime-deep"}>Ntemba</span>360
    </span>
  );
}
