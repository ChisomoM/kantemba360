import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import dayjs from "dayjs";
import relativeTime from "dayjs/plugin/relativeTime";
import { ArrowLeft, Bot, Send, UserRound } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { FormError } from "@/components/brand/Field";
import { inboxApi } from "@/lib/api/endpoints";
import type { ChatMessage, Conversation } from "@/lib/api/types";
import { cn } from "@/lib/utils";

dayjs.extend(relativeTime);

function customerLabel(c: Conversation) {
  return c.customer_name || `+${c.customer_wa_id}`;
}

function errorText(err: unknown, fallback: string) {
  return err instanceof Error ? err.message : fallback;
}

export default function Inbox() {
  const [convs, setConvs] = useState<Conversation[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [openID, setOpenID] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setConvs(await inboxApi.list());
      setError(null);
    } catch (err) {
      setError(errorText(err, "Could not load chats"));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    load();
    const t = setInterval(load, 10_000);
    return () => clearInterval(t);
  }, [load]);

  const open = convs.find((c) => c.id === openID) ?? null;

  return (
    <div className="max-w-6xl space-y-6">
      <header className="space-y-1">
        <h1 className="text-4xl">Inbox</h1>
        <p className="text-sm text-muted-foreground">
          Your customers' WhatsApp chats. The assistant answers unless you take a chat over.
        </p>
      </header>
      <FormError message={error} />

      <div className="grid overflow-hidden rounded-lg border bg-card md:h-[70vh] md:grid-cols-[20rem_1fr]">
        <ul className={cn("overflow-y-auto border-r", open && "hidden md:block")}>
          {loading && <li className="p-4 text-sm text-muted-foreground">Loading chats</li>}
          {!loading && convs.length === 0 && (
            <li className="p-4 text-sm text-muted-foreground">
              No chats yet. They show up here once customers message your WhatsApp number.
            </li>
          )}
          {convs.map((c) => (
            <li key={c.id}>
              <button
                onClick={() => setOpenID(c.id)}
                className={cn(
                  "flex w-full flex-col gap-1 border-b px-4 py-3 text-left hover:bg-muted/60",
                  c.id === openID && "bg-muted",
                )}
              >
                <span className="flex items-center justify-between gap-2">
                  <span className="truncate font-medium">{customerLabel(c)}</span>
                  <span className="shrink-0 text-xs text-muted-foreground">
                    {c.last_message_at ? dayjs(c.last_message_at).fromNow() : ""}
                  </span>
                </span>
                <span className="flex items-center gap-2 text-sm text-muted-foreground">
                  {c.mode === "human" ? (
                    <UserRound className="h-3.5 w-3.5 shrink-0 text-lime-deep" aria-label="You are answering" />
                  ) : (
                    <Bot className="h-3.5 w-3.5 shrink-0" aria-label="The assistant is answering" />
                  )}
                  <span className="truncate">
                    {c.last_direction === "outbound" ? "You: " : ""}
                    {c.last_message || "No messages"}
                  </span>
                </span>
              </button>
            </li>
          ))}
        </ul>

        <section className={cn("flex min-h-[60vh] flex-col md:min-h-0", !open && "hidden md:flex")}>
          {open ? (
            <Chat key={open.id} conv={open} onBack={() => setOpenID(null)} onChanged={load} />
          ) : (
            <p className="m-auto p-6 text-sm text-muted-foreground">Choose a chat to read it.</p>
          )}
        </section>
      </div>
    </div>
  );
}

function Chat({ conv, onBack, onChanged }: { conv: Conversation; onBack: () => void; onChanged: () => void }) {
  const [msgs, setMsgs] = useState<ChatMessage[]>([]);
  const [text, setText] = useState("");
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const bottom = useRef<HTMLDivElement>(null);
  const count = useRef(0);

  const load = useCallback(async () => {
    try {
      const list = await inboxApi.messages(conv.id);
      setMsgs(list);
      if (list.length !== count.current) {
        count.current = list.length;
        requestAnimationFrame(() => bottom.current?.scrollIntoView({ block: "end" }));
      }
    } catch (err) {
      setError(errorText(err, "Could not load messages"));
    }
  }, [conv.id]);

  useEffect(() => {
    load();
    const t = setInterval(load, 5_000);
    return () => clearInterval(t);
  }, [load]);

  async function send(e: FormEvent) {
    e.preventDefault();
    if (!text.trim()) return;
    setSending(true);
    setError(null);
    try {
      await inboxApi.reply(conv.id, text.trim());
      setText("");
      await load();
      onChanged();
    } catch (err) {
      setError(errorText(err, "Could not send"));
    } finally {
      setSending(false);
    }
  }

  async function setMode(mode: "bot" | "human") {
    try {
      await inboxApi.setMode(conv.id, mode);
      toast.success(mode === "bot" ? "The assistant is answering again" : "You're answering this chat");
      onChanged();
    } catch (err) {
      toast.error(errorText(err, "Could not change who answers"));
    }
  }

  return (
    <>
      <div className="flex items-center gap-3 border-b px-4 py-3">
        <button onClick={onBack} className="rounded-md p-1 hover:bg-muted md:hidden" aria-label="Back to chats">
          <ArrowLeft className="h-4 w-4" />
        </button>
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium">{customerLabel(conv)}</p>
          <p className="text-xs text-muted-foreground">
            +{conv.customer_wa_id} · {conv.mode === "human" ? "You're answering" : "The assistant is answering"}
          </p>
        </div>
        {conv.mode === "human" ? (
          <Button size="sm" variant="outline" onClick={() => setMode("bot")}>
            <Bot /> Hand to assistant
          </Button>
        ) : (
          <Button size="sm" variant="outline" onClick={() => setMode("human")}>
            <UserRound /> Take over
          </Button>
        )}
      </div>

      <div className="flex-1 space-y-2 overflow-y-auto bg-muted/30 p-4">
        {msgs.map((m) => (
          <div key={m.id} className={cn("flex", m.direction === "outbound" ? "justify-end" : "justify-start")}>
            <div
              className={cn(
                "max-w-[80%] whitespace-pre-wrap rounded-lg px-3 py-2 text-sm shadow-sm",
                m.direction === "outbound" ? "bg-lime/40 text-pine" : "bg-card",
              )}
            >
              {m.body || <span className="italic text-muted-foreground">[{m.type}]</span>}
              <span className="mt-1 block text-right text-[11px] text-muted-foreground">
                {dayjs(m.sent_at).format("D MMM HH:mm")}
                {m.direction === "outbound" && ` · ${m.sent_by_user_id ? "staff" : "assistant"} · ${m.status}`}
              </span>
              {m.status === "failed" && m.error && <span className="block text-xs text-destructive">{m.error}</span>}
            </div>
          </div>
        ))}
        <div ref={bottom} />
      </div>

      <form onSubmit={send} className="space-y-2 border-t p-3">
        {!conv.window_open && (
          <p className="text-xs text-muted-foreground">
            The customer last wrote more than 24 hours ago, so WhatsApp won't deliver a free message until they write
            again. Order updates still reach them as approved templates.
          </p>
        )}
        <FormError message={error} />
        <div className="flex items-end gap-2">
          <Textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                e.currentTarget.form?.requestSubmit();
              }
            }}
            placeholder={conv.window_open ? "Write a reply. Sending takes the chat over." : "Waiting for the customer"}
            disabled={!conv.window_open || sending}
            rows={2}
            className="min-h-0 resize-none"
          />
          <Button type="submit" disabled={!conv.window_open || sending || !text.trim()} aria-label="Send">
            <Send />
          </Button>
        </div>
      </form>
    </>
  );
}
