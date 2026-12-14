import { useEffect, useState, type FormEvent } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { FormError } from "@/components/brand/Field";
import { kwacha, toKwachaInput, toNgwee } from "@/lib/money";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { shopsApi } from "@/lib/api/endpoints";
import type { Shop } from "@/lib/api/types";
import { useAuth } from "@/lib/context/useAuth";

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-xs uppercase tracking-wide text-muted-foreground">{label}</dt>
      <dd className="mt-0.5 font-medium">{value || "Not set"}</dd>
    </div>
  );
}

export default function Dashboard() {
  const { user } = useAuth();
  const [shop, setShop] = useState<Shop | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    shopsApi
      .mine()
      .then(setShop)
      .catch((err: unknown) => setError(err instanceof Error ? err.message : "Could not load your shop"));
  }, []);

  return (
    <div className="max-w-4xl space-y-8">
      <header className="space-y-1">
        <p className="text-sm font-medium text-lime-deep">Hello {user?.first_name || "there"}</p>
        <h1 className="text-4xl">{shop?.display_name ?? "Your shop"}</h1>
      </header>

      {error && <p className="rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">{error}</p>}

      {shop && (
        <Card>
          <CardHeader>
            <CardTitle className="font-display text-xl">Shop details</CardTitle>
            <CardDescription>What customers will see once your WhatsApp number is connected.</CardDescription>
          </CardHeader>
          <CardContent>
            <dl className="grid gap-5 sm:grid-cols-2">
              <Detail label="Shop link" value={shop.slug} />
              <Detail label="Contact number" value={shop.contact_phone} />
              <Detail label="Currency" value={shop.currency} />
              <Detail label="Status" value={shop.status === "active" ? "Open" : shop.status} />
              <Detail label="ZRA TPIN" value={shop.tpin} />
              <Detail label="Delivery" value={deliverySummary(shop)} />
            </dl>
          </CardContent>
        </Card>
      )}

      {shop && <DeliveryCard shop={shop} onSaved={setShop} />}

      <Card className="border-none bg-pine text-background">
        <CardHeader>
          <CardTitle className="font-display text-xl text-lime">Taking orders in WhatsApp</CardTitle>
          <CardDescription className="text-pine-100">
            Add your products, then customers who message your shop's WhatsApp number can browse, order and choose
            pickup or delivery. New orders show under Orders, and you get a WhatsApp message for each one.
          </CardDescription>
        </CardHeader>
      </Card>
    </div>
  );
}

function deliverySummary(shop: Shop) {
  const d = shop.delivery_options;
  const fee = d.delivery_fee_ngwee ? ` (${kwacha(d.delivery_fee_ngwee)})` : "";
  if (d.pickup && d.delivery) return `Pickup and delivery${fee}`;
  if (d.delivery) return `Delivery only${fee}`;
  return "Pickup only";
}

function DeliveryCard({ shop, onSaved }: { shop: Shop; onSaved: (s: Shop) => void }) {
  const d = shop.delivery_options;
  const [pickup, setPickup] = useState(d.pickup ?? true);
  const [delivery, setDelivery] = useState(d.delivery ?? false);
  const [fee, setFee] = useState(toKwachaInput(d.delivery_fee_ngwee ?? 0));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (!pickup && !delivery) {
      setError("Offer pickup, delivery or both.");
      return;
    }
    const feeNgwee = fee.trim() === "" ? 0 : toNgwee(fee);
    if (feeNgwee === null) {
      setError("Enter the delivery fee in kwacha, for example 30.");
      return;
    }
    setSaving(true);
    setError(null);
    try {
      onSaved(await shopsApi.update({ delivery_options: { pickup, delivery, delivery_fee_ngwee: delivery ? feeNgwee : 0 } }));
      toast.success("Delivery options saved");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not save");
    } finally {
      setSaving(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="font-display text-xl">Pickup and delivery</CardTitle>
        <CardDescription>Customers choose one of these when they check out in WhatsApp.</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={onSubmit} className="space-y-4">
          <div className="flex items-center justify-between">
            <Label htmlFor="d-pickup">Customers can pick up from the shop</Label>
            <Switch id="d-pickup" checked={pickup} onCheckedChange={setPickup} />
          </div>
          <div className="flex items-center justify-between">
            <Label htmlFor="d-delivery">You deliver</Label>
            <Switch id="d-delivery" checked={delivery} onCheckedChange={setDelivery} />
          </div>
          {delivery && (
            <div className="max-w-[12rem] space-y-1.5">
              <Label htmlFor="d-fee">Delivery fee (K)</Label>
              <Input id="d-fee" inputMode="decimal" value={fee} onChange={(e) => setFee(e.target.value)} />
            </div>
          )}
          <FormError message={error} />
          <Button type="submit" disabled={saving}>
            {saving ? "Saving" : "Save"}
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}
