import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Copy, Link2, MoreHorizontal, UserPlus } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Field, FormError } from "@/components/brand/Field";
import { teamApi } from "@/lib/api/endpoints";
import type { Member, Role } from "@/lib/api/types";
import { useAuth } from "@/lib/context/useAuth";
import { cn } from "@/lib/utils";

function errorText(err: unknown, fallback: string) {
  return err instanceof Error ? err.message : fallback;
}

const roleHelp: Record<Role, string> = {
  owner:
    "Everything, including products, settings, WhatsApp and the team. With a WhatsApp number, they can also run the shop from WhatsApp.",
  staff: "Orders and customer chats: moving orders on and answering customers. They can see the rest but not change it.",
};

export default function Team() {
  const { user } = useAuth();
  const isOwner = user?.role_slug === "owner";
  const [team, setTeam] = useState<Member[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [adding, setAdding] = useState(false);
  const [link, setLink] = useState<{ name: string; url: string } | null>(null);

  const load = useCallback(async () => {
    try {
      setTeam(await teamApi.list());
      setError(null);
    } catch (err) {
      setError(errorText(err, "Could not load the team"));
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  async function change(m: Member, input: Parameters<typeof teamApi.update>[1], done: string) {
    try {
      await teamApi.update(m.id, input);
      toast.success(done);
      load();
    } catch (err) {
      toast.error(errorText(err, "Could not save"));
    }
  }

  async function remove(m: Member) {
    if (!window.confirm(`Remove ${m.first_name} from the shop? They're signed out at once.`)) return;
    try {
      await teamApi.remove(m.id);
      toast.success(`${m.first_name} was removed`);
      load();
    } catch (err) {
      toast.error(errorText(err, "Could not remove"));
    }
  }

  async function newLink(m: Member) {
    try {
      const r = await teamApi.reinvite(m.id);
      setLink({ name: m.first_name, url: r.invite_link });
    } catch (err) {
      toast.error(errorText(err, "Could not make a link"));
    }
  }

  return (
    <div className="max-w-4xl space-y-8">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-4xl">Team</h1>
          <p className="text-sm text-muted-foreground">Who can sign in to this shop's dashboard.</p>
        </div>
        {isOwner && (
          <Button onClick={() => setAdding(true)}>
            <UserPlus /> Add someone
          </Button>
        )}
      </header>
      <FormError message={error} />

      <Card>
        <CardContent className="p-0">
          <ul className="divide-y">
            {team.map((m) => (
              <li key={m.id} className={cn("flex items-center gap-4 px-5 py-4", !m.is_active && "opacity-60")}>
                <div className="min-w-0 flex-1">
                  <p className="font-medium">
                    {m.first_name} {m.last_name}
                    {m.is_you && <span className="text-muted-foreground"> (you)</span>}
                  </p>
                  <p className="truncate text-sm text-muted-foreground">
                    {m.email}
                    {m.phone ? ` · ${m.phone}` : ""}
                  </p>
                </div>
                <span className="hidden text-xs text-muted-foreground sm:inline">
                  {!m.is_active ? "Turned off" : m.invited ? "Hasn't set a password yet" : ""}
                </span>
                <span
                  className={cn(
                    "rounded-full px-2.5 py-0.5 text-xs font-semibold",
                    m.role === "owner" ? "bg-pine text-lime" : "bg-muted text-muted-foreground",
                  )}
                >
                  {m.role === "owner" ? "Owner" : "Staff"}
                </span>
                {isOwner && !m.is_you && (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon" aria-label={`Options for ${m.first_name}`}>
                        <MoreHorizontal />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      {m.role === "staff" ? (
                        <DropdownMenuItem onSelect={() => change(m, { role: "owner" }, `${m.first_name} is now an owner`)}>
                          Make owner
                        </DropdownMenuItem>
                      ) : (
                        <DropdownMenuItem onSelect={() => change(m, { role: "staff" }, `${m.first_name} is now staff`)}>
                          Make staff
                        </DropdownMenuItem>
                      )}
                      {m.is_active && (
                        <DropdownMenuItem onSelect={() => newLink(m)}>
                          {m.invited ? "New sign-up link" : "Password reset link"}
                        </DropdownMenuItem>
                      )}
                      <DropdownMenuSeparator />
                      {m.is_active ? (
                        <DropdownMenuItem
                          onSelect={() => change(m, { is_active: false }, `${m.first_name} can't sign in now`)}
                        >
                          Turn off sign-in
                        </DropdownMenuItem>
                      ) : (
                        <DropdownMenuItem onSelect={() => change(m, { is_active: true }, `${m.first_name} can sign in again`)}>
                          Turn sign-in back on
                        </DropdownMenuItem>
                      )}
                      <DropdownMenuItem className="text-destructive" onSelect={() => remove(m)}>
                        Remove from shop
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
              </li>
            ))}
          </ul>
        </CardContent>
      </Card>

      <Card className="border-dashed">
        <CardHeader>
          <CardTitle className="font-display text-lg">What each role can do</CardTitle>
        </CardHeader>
        <CardContent className="space-y-2 text-sm">
          <p>
            <span className="font-semibold">Owner:</span> {roleHelp.owner}
          </p>
          <p>
            <span className="font-semibold">Staff:</span> {roleHelp.staff}
          </p>
        </CardContent>
      </Card>

      <AddDialog
        open={adding}
        onClose={() => setAdding(false)}
        onAdded={(name, url) => {
          setAdding(false);
          setLink({ name, url });
          load();
        }}
      />
      <LinkDialog link={link} onClose={() => setLink(null)} />
    </div>
  );
}

function AddDialog({
  open,
  onClose,
  onAdded,
}: {
  open: boolean;
  onClose: () => void;
  onAdded: (name: string, url: string) => void;
}) {
  const [first, setFirst] = useState("");
  const [last, setLast] = useState("");
  const [email, setEmail] = useState("");
  const [phone, setPhone] = useState("");
  const [role, setRole] = useState<Role>("staff");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      const r = await teamApi.add({ first_name: first, last_name: last, email, phone, role });
      onAdded(r.member.first_name, r.invite_link);
      setFirst("");
      setLast("");
      setEmail("");
      setPhone("");
      setRole("staff");
    } catch (err) {
      setError(errorText(err, "Could not add them"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add someone to the shop</DialogTitle>
          <DialogDescription>They get a link to choose their own password.</DialogDescription>
        </DialogHeader>
        <form onSubmit={onSubmit} className="space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <Field id="m-first" label="First name" value={first} onChange={(e) => setFirst(e.target.value)} required />
            <Field id="m-last" label="Last name" value={last} onChange={(e) => setLast(e.target.value)} />
          </div>
          <Field id="m-email" label="Email" type="email" value={email} onChange={(e) => setEmail(e.target.value)} required />
          <Field
            id="m-phone"
            label="WhatsApp number (optional)"
            inputMode="tel"
            placeholder="0971234567"
            value={phone}
            onChange={(e) => setPhone(e.target.value)}
            hint="An owner with a WhatsApp number can run the shop from WhatsApp."
          />
          <div className="space-y-2">
            <Label>Role</Label>
            <RadioGroup value={role} onValueChange={(v) => setRole(v as Role)} className="space-y-2">
              {(["staff", "owner"] as Role[]).map((r) => (
                <label key={r} className="flex items-start gap-3 rounded-md border p-3 text-sm">
                  <RadioGroupItem value={r} className="mt-0.5" />
                  <span>
                    <span className="font-medium">{r === "owner" ? "Owner" : "Staff"}</span>
                    <span className="block text-muted-foreground">{roleHelp[r]}</span>
                  </span>
                </label>
              ))}
            </RadioGroup>
          </div>
          <FormError message={error} />
          <Button type="submit" disabled={saving} className="w-full">
            {saving ? "Adding" : "Add"}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function LinkDialog({ link, onClose }: { link: { name: string; url: string } | null; onClose: () => void }) {
  async function copy() {
    if (!link) return;
    try {
      await navigator.clipboard.writeText(link.url);
      toast.success("Link copied");
    } catch {
      toast.error("Could not copy. Select the link and copy it instead.");
    }
  }
  return (
    <Dialog open={link !== null} onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Link2 className="h-5 w-5" /> Send {link?.name} this link
          </DialogTitle>
          <DialogDescription>
            It lets them choose a password, works once and stops after 3 days. We also email it when email is set up.
            You can send it over WhatsApp.
          </DialogDescription>
        </DialogHeader>
        <div className="flex gap-2">
          <Input readOnly value={link?.url ?? ""} onFocus={(e) => e.currentTarget.select()} />
          <Button onClick={copy} variant="outline" aria-label="Copy link">
            <Copy />
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
