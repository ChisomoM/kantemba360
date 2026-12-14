import { useCallback, useEffect, useState } from "react";
import dayjs from "dayjs";
import relativeTime from "dayjs/plugin/relativeTime";
import { RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { FormError } from "@/components/brand/Field";
import { ordersApi } from "@/lib/api/endpoints";
import type { Order, OrderStatus } from "@/lib/api/types";
import { kwacha } from "@/lib/money";
import { cn } from "@/lib/utils";

dayjs.extend(relativeTime);

const statusLabel: Record<OrderStatus, string> = {
  draft: "Draft",
  awaiting_payment: "Waiting for payment",
  payment_failed: "Payment failed",
  paid: "Paid",
  preparing: "Preparing",
  ready: "Ready",
  completed: "Done",
  cancelled: "Cancelled",
};

const statusTone: Record<OrderStatus, string> = {
  draft: "bg-muted text-muted-foreground",
  awaiting_payment: "bg-amber-100 text-amber-900",
  payment_failed: "bg-destructive/10 text-destructive",
  paid: "bg-lime/40 text-pine",
  preparing: "bg-sky-100 text-sky-900",
  ready: "bg-pine text-lime",
  completed: "bg-muted text-muted-foreground",
  cancelled: "bg-muted text-muted-foreground line-through",
};

// What the button for each next step says.
const actionLabel: Partial<Record<OrderStatus, string>> = {
  paid: "Mark as paid",
  preparing: "Start preparing",
  ready: "Mark ready",
  completed: "Mark done",
  cancelled: "Cancel order",
};

const tabs: { label: string; status: string }[] = [
  { label: "Open", status: "awaiting_payment,payment_failed,paid,preparing,ready" },
  { label: "To prepare", status: "paid,preparing" },
  { label: "Ready", status: "ready" },
  { label: "Done", status: "completed" },
  { label: "Cancelled", status: "cancelled" },
  { label: "All", status: "" },
];

function StatusPill({ status }: { status: OrderStatus }) {
  return (
    <span className={cn("whitespace-nowrap rounded-full px-2.5 py-0.5 text-xs font-semibold", statusTone[status])}>
      {statusLabel[status]}
    </span>
  );
}

export default function Orders() {
  const [tab, setTab] = useState(0);
  const [orders, setOrders] = useState<Order[]>([]);
  const [total, setTotal] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [openID, setOpenID] = useState<string | null>(null);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const page = await ordersApi.list(tabs[tab].status);
      setOrders(page.items);
      setTotal(page.total);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not load orders");
    } finally {
      setLoading(false);
    }
  }, [tab]);

  useEffect(() => {
    load();
    const t = setInterval(load, 30_000); // new WhatsApp orders show up without a reload
    return () => clearInterval(t);
  }, [load]);

  return (
    <div className="max-w-5xl space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-4xl">Orders</h1>
          <p className="text-sm text-muted-foreground">
            Orders customers placed in WhatsApp. They hear from you here each time you move an order on.
          </p>
        </div>
        <Button variant="outline" onClick={load} disabled={loading}>
          <RefreshCw className={cn(loading && "animate-spin")} /> Refresh
        </Button>
      </header>

      <nav className="flex gap-1 overflow-x-auto border-b">
        {tabs.map((t, i) => (
          <button
            key={t.label}
            onClick={() => setTab(i)}
            className={cn(
              "-mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm font-medium",
              i === tab ? "border-lime-deep text-foreground" : "border-transparent text-muted-foreground hover:text-foreground",
            )}
          >
            {t.label}
          </button>
        ))}
      </nav>

      <FormError message={error} />

      {!loading && orders.length === 0 && !error && (
        <Card>
          <CardContent className="py-10 text-center text-sm text-muted-foreground">No orders here yet.</CardContent>
        </Card>
      )}

      {orders.length > 0 && (
        <div className="overflow-x-auto rounded-lg border bg-card">
          <table className="w-full text-sm">
            <thead className="border-b text-left text-xs uppercase tracking-wide text-muted-foreground">
              <tr>
                <th className="p-3">Order</th>
                <th className="p-3">Customer</th>
                <th className="p-3">Items</th>
                <th className="p-3 text-right">Total</th>
                <th className="p-3">Status</th>
                <th className="p-3">Placed</th>
              </tr>
            </thead>
            <tbody className="divide-y">
              {orders.map((o) => (
                <tr key={o.id} onClick={() => setOpenID(o.id)} className="cursor-pointer hover:bg-muted/50">
                  <td className="p-3 font-medium">#{o.number}</td>
                  <td className="p-3">
                    {o.customer_name || "Customer"}
                    <span className="block text-xs text-muted-foreground">+{o.customer_wa_id}</span>
                  </td>
                  <td className="max-w-[16rem] truncate p-3 text-muted-foreground">
                    {o.items.map((it) => `${it.qty} x ${it.name}`).join(", ")}
                  </td>
                  <td className="p-3 text-right font-medium">{o.total}</td>
                  <td className="p-3">
                    <StatusPill status={o.status} />
                  </td>
                  <td className="whitespace-nowrap p-3 text-muted-foreground" title={dayjs(o.placed_at).format("D MMM YYYY, HH:mm")}>
                    {dayjs(o.placed_at).fromNow()}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {total > orders.length && <p className="text-sm text-muted-foreground">Showing the newest {orders.length} of {total}.</p>}

      {openID && (
        <OrderSheet
          id={openID}
          onClose={() => setOpenID(null)}
          onChanged={load}
        />
      )}
    </div>
  );
}

function OrderSheet({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const [order, setOrder] = useState<Order | null>(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    ordersApi
      .get(id)
      .then(setOrder)
      .catch((err: unknown) => setError(err instanceof Error ? err.message : "Could not load the order"));
  }, [id]);

  async function move(status: OrderStatus) {
    if (!order) return;
    if (status === "cancelled" && !window.confirm(`Cancel order #${order.number}? The customer is told and stock goes back.`)) return;
    setBusy(true);
    setError(null);
    try {
      const next = await ordersApi.move(order.id, status, note.trim());
      setOrder(await ordersApi.get(next.id));
      setNote("");
      toast.success(`Order #${next.number}: ${statusLabel[next.status]}`);
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not update the order");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent className="w-full overflow-y-auto sm:max-w-md">
        {order ? (
          <>
            <SheetHeader>
              <SheetTitle className="font-display text-2xl">Order #{order.number}</SheetTitle>
              <SheetDescription>
                {order.customer_name || "Customer"}, +{order.customer_wa_id}
              </SheetDescription>
            </SheetHeader>
            <div className="mt-6 space-y-6 text-sm">
              <div className="flex items-center justify-between">
                <StatusPill status={order.status} />
                <span className="text-muted-foreground">{dayjs(order.placed_at).format("D MMM, HH:mm")}</span>
              </div>

              <ul className="space-y-2">
                {order.items.map((it, i) => (
                  <li key={i} className="flex justify-between gap-4">
                    <span>
                      {it.qty} x {it.name}
                    </span>
                    <span>{kwacha(it.line_total_ngwee)}</span>
                  </li>
                ))}
                {order.delivery_fee_ngwee > 0 && (
                  <li className="flex justify-between text-muted-foreground">
                    <span>Delivery</span>
                    <span>{kwacha(order.delivery_fee_ngwee)}</span>
                  </li>
                )}
                <li className="flex justify-between border-t pt-2 font-semibold">
                  <span>Total</span>
                  <span>{order.total}</span>
                </li>
              </ul>

              <div>
                <p className="text-xs uppercase tracking-wide text-muted-foreground">
                  {order.fulfilment === "delivery" ? "Delivery to" : "Pickup"}
                </p>
                <p className="mt-0.5">{order.fulfilment === "delivery" ? order.address : "The customer collects from the shop."}</p>
              </div>

              {order.next_statuses.length > 0 && (
                <div className="space-y-2">
                  <label htmlFor="o-note" className="text-xs uppercase tracking-wide text-muted-foreground">
                    Note to the customer (optional)
                  </label>
                  <input
                    id="o-note"
                    className="h-10 w-full rounded-md border border-input bg-background px-3"
                    placeholder="e.g. Your driver is Banda, 0977 000 000"
                    value={note}
                    maxLength={300}
                    onChange={(e) => setNote(e.target.value)}
                  />
                  <div className="flex flex-wrap gap-2">
                    {order.next_statuses.map((s) => (
                      <Button
                        key={s}
                        variant={s === "cancelled" ? "outline" : "default"}
                        className={cn(s === "cancelled" && "text-destructive")}
                        disabled={busy}
                        onClick={() => move(s)}
                      >
                        {actionLabel[s] ?? statusLabel[s]}
                      </Button>
                    ))}
                  </div>
                  {order.status === "awaiting_payment" && (
                    <p className="text-xs text-muted-foreground">
                      Mark as paid only once the money has reached you, for example cash on pickup.
                    </p>
                  )}
                </div>
              )}

              {order.events && order.events.length > 0 && (
                <div>
                  <p className="text-xs uppercase tracking-wide text-muted-foreground">History</p>
                  <ol className="mt-2 space-y-1.5">
                    {order.events.map((ev, i) => (
                      <li key={i} className="flex justify-between gap-4">
                        <span>
                          {statusLabel[ev.to as OrderStatus] ?? ev.to}
                          {ev.note && <span className="block text-xs text-muted-foreground">{ev.note}</span>}
                        </span>
                        <span className="whitespace-nowrap text-muted-foreground">{dayjs(ev.at).format("D MMM, HH:mm")}</span>
                      </li>
                    ))}
                  </ol>
                </div>
              )}
              <FormError message={error} />
            </div>
          </>
        ) : (
          <FormError message={error} />
        )}
      </SheetContent>
    </Sheet>
  );
}
