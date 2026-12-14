import { useState, type FormEvent } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { FormError } from "@/components/brand/Field";
import { shopsApi } from "@/lib/api/endpoints";
import type { Shop } from "@/lib/api/types";
import { toKwachaInput, toNgwee } from "@/lib/money";

export function DeliveryCard({ shop, onSaved }: { shop: Shop; onSaved: (s: Shop) => void }) {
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
