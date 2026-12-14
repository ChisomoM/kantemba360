import { useCallback, useEffect, useState, type FormEvent } from "react";
import dayjs from "dayjs";
import { RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/alert-dialog";
import { Field, FormError } from "@/components/brand/Field";
import { whatsappApi } from "@/lib/api/endpoints";
import type { ChannelAccount, MessageTemplate } from "@/lib/api/types";
import { useAuth } from "@/lib/context/useAuth";
import { cn } from "@/lib/utils";

function errorText(err: unknown, fallback: string) {
  return err instanceof Error ? err.message : fallback;
}

// What each template is for, in the words a shop owner would use.
const templatePurpose: Record<string, string> = {
  kt_order_paid: "Payment received",
  kt_order_preparing: "Order being prepared",
  kt_order_ready_pickup: "Ready for pickup",
  kt_order_out_for_delivery: "On its way",
  kt_order_completed: "Order complete",
  kt_order_cancelled: "Order cancelled",
};

const statusText: Record<string, { label: string; tone: string }> = {
  APPROVED: { label: "Approved", tone: "bg-lime/40 text-pine" },
  PENDING: { label: "In review", tone: "bg-amber-100 text-amber-900" },
  REJECTED: { label: "Rejected", tone: "bg-destructive/10 text-destructive" },
  PAUSED: { label: "Paused", tone: "bg-amber-100 text-amber-900" },
  DISABLED: { label: "Turned off", tone: "bg-destructive/10 text-destructive" },
  NOT_SUBMITTED: { label: "Not sent", tone: "bg-destructive/10 text-destructive" },
};

export default function WhatsApp() {
  const { user } = useAuth();
  const isOwner = user?.role_slug === "owner";
  const [accounts, setAccounts] = useState<ChannelAccount[] | null>(null);
  const [templates, setTemplates] = useState<MessageTemplate[]>([]);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [a, t] = await Promise.all([whatsappApi.accounts(), whatsappApi.templates()]);
      setAccounts(a);
      setTemplates(t);
      setError(null);
    } catch (err) {
      setError(errorText(err, "Could not load your WhatsApp settings"));
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const account = accounts?.[0];

  return (
    <div className="max-w-4xl space-y-8">
      <header className="space-y-1">
        <h1 className="text-4xl">WhatsApp</h1>
        <p className="text-sm text-muted-foreground">The number your customers message to browse and order.</p>
      </header>
      <FormError message={error} />

      {accounts && account && <AccountCard account={account} canManage={isOwner} onChanged={load} />}
      {accounts && !account &&
        (isOwner ? (
          <ConnectCard onConnected={load} />
        ) : (
          <p className="text-sm text-muted-foreground">No number is connected yet. A shop owner can connect one here.</p>
        ))}

      {account && <TemplatesCard templates={templates} canSync={isOwner} onSynced={load} />}
    </div>
  );
}

function AccountCard({
  account,
  canManage,
  onChanged,
}: {
  account: ChannelAccount;
  canManage: boolean;
  onChanged: () => void;
}) {
  async function disconnect() {
    try {
      await whatsappApi.disconnect(account.id);
      toast.success("WhatsApp number disconnected");
      onChanged();
    } catch (err) {
      toast.error(errorText(err, "Could not disconnect"));
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="font-display text-xl">{account.display_number || "Connected number"}</CardTitle>
        <CardDescription>
          {account.verified_name ? `Shows as ${account.verified_name}. ` : ""}Connected{" "}
          {dayjs(account.created_at).format("D MMM YYYY")}.
        </CardDescription>
      </CardHeader>
      <CardContent className="flex flex-wrap items-center justify-between gap-4">
        <dl className="grid gap-1 text-sm">
          <div>
            <dt className="inline text-muted-foreground">Phone number ID: </dt>
            <dd className="inline font-mono">{account.phone_number_id}</dd>
          </div>
          <div>
            <dt className="inline text-muted-foreground">Business account ID: </dt>
            <dd className="inline font-mono">{account.waba_id || "Not set"}</dd>
          </div>
        </dl>
        {canManage && (
          <AlertDialog>
            <AlertDialogTrigger asChild>
              <Button variant="outline">Disconnect</Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>Disconnect this number?</AlertDialogTitle>
                <AlertDialogDescription>
                  Customers who message it will get no answer until you connect a number again. Your chats and orders
                  stay.
                </AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>Keep it</AlertDialogCancel>
                <AlertDialogAction onClick={disconnect}>Disconnect</AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        )}
      </CardContent>
    </Card>
  );
}

function ConnectCard({ onConnected }: { onConnected: () => void }) {
  const [phoneID, setPhoneID] = useState("");
  const [wabaID, setWabaID] = useState("");
  const [token, setToken] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      await whatsappApi.connect({
        phone_number_id: phoneID.trim(),
        waba_id: wabaID.trim(),
        access_token: token.trim(),
      });
      setToken("");
      toast.success("WhatsApp number connected. Message templates are on their way to Meta for review.");
      onConnected();
    } catch (err) {
      setError(errorText(err, "Could not connect"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="font-display text-xl">Connect your WhatsApp number</CardTitle>
        <CardDescription>
          Copy these from your Meta app, under WhatsApp, then API Setup. We check them with Meta and keep the token
          encrypted.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={onSubmit} className="space-y-4">
          <Field
            id="wa-phone"
            label="Phone number ID"
            inputMode="numeric"
            value={phoneID}
            onChange={(e) => setPhoneID(e.target.value)}
            required
          />
          <Field
            id="wa-waba"
            label="WhatsApp Business Account ID"
            inputMode="numeric"
            value={wabaID}
            onChange={(e) => setWabaID(e.target.value)}
            hint="Needed for the message templates WhatsApp uses after 24 hours."
            required
          />
          <Field
            id="wa-token"
            label="Access token"
            type="password"
            autoComplete="off"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            hint="A system user token lasts; the temporary one from API Setup stops after about a day."
            required
          />
          <FormError message={error} />
          <Button type="submit" disabled={saving}>
            {saving ? "Checking with Meta" : "Connect"}
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}

function TemplatesCard({
  templates,
  canSync,
  onSynced,
}: {
  templates: MessageTemplate[];
  canSync: boolean;
  onSynced: () => void;
}) {
  const [syncing, setSyncing] = useState(false);

  async function sync() {
    setSyncing(true);
    try {
      await whatsappApi.syncTemplates();
      toast.success("Asked Meta for the latest. Check back in a minute.");
      setTimeout(onSynced, 5_000);
    } catch (err) {
      toast.error(errorText(err, "Could not check templates"));
    } finally {
      setSyncing(false);
    }
  }

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-4 space-y-0">
        <div className="space-y-1.5">
          <CardTitle className="font-display text-xl">Order update templates</CardTitle>
          <CardDescription>
            When a customer last wrote more than 24 hours ago, WhatsApp only delivers messages Meta has approved. These
            carry order updates then.
          </CardDescription>
        </div>
        {canSync && (
          <Button variant="outline" size="sm" onClick={sync} disabled={syncing}>
            <RefreshCw className={cn(syncing && "animate-spin")} /> Check again
          </Button>
        )}
      </CardHeader>
      <CardContent>
        {templates.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            None yet. They're sent to Meta a minute or so after you connect a number with its business account ID.
          </p>
        ) : (
          <ul className="divide-y">
            {templates.map((t) => {
              const s = statusText[t.status] ?? { label: t.status, tone: "bg-muted text-muted-foreground" };
              const note = t.reason || t.error;
              return (
                <li key={`${t.name}-${t.language}`} className="flex flex-wrap items-center justify-between gap-2 py-3">
                  <div className="min-w-0">
                    <p className="font-medium">{templatePurpose[t.name] ?? t.name}</p>
                    <p className="text-xs text-muted-foreground">
                      {t.name}
                      {note ? ` · ${note}` : ""}
                    </p>
                  </div>
                  <span className={cn("rounded-full px-2.5 py-0.5 text-xs font-semibold", s.tone)}>{s.label}</span>
                </li>
              );
            })}
          </ul>
        )}
      </CardContent>
    </Card>
  );
}
