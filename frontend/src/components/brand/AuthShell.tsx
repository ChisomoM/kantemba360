import type { ReactNode } from "react";
import { Logo } from "./Logo";

/** Two-panel layout for sign-in pages: brand panel and form. */
export function AuthShell({ title, subtitle, children }: { title: string; subtitle?: string; children: ReactNode }) {
  return (
    <div className="grid min-h-screen lg:grid-cols-[minmax(0,5fr)_minmax(0,7fr)]">
      <aside className="hidden flex-col justify-between bg-pine p-10 text-background lg:flex">
        <Logo tone="light" />
        <div className="space-y-4">
          <h2 className="text-4xl leading-tight">
            Your shop, open on <span className="text-lime">WhatsApp</span>.
          </h2>
          <p className="max-w-sm text-pine-100">
            Customers order in the chat they already use. You run the shop from your phone.
          </p>
        </div>
        <p className="text-sm text-pine-100/70">Made in Zambia</p>
      </aside>
      <main className="flex items-center justify-center px-5 py-10">
        <div className="w-full max-w-md space-y-6">
          <Logo className="lg:hidden" />
          <div className="space-y-1">
            <h1 className="text-3xl">{title}</h1>
            {subtitle && <p className="text-muted-foreground">{subtitle}</p>}
          </div>
          {children}
        </div>
      </main>
    </div>
  );
}
