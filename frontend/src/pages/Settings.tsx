import { useEffect, useState, type FormEvent } from "react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { Field, FormError } from "@/components/brand/Field";
import { DeliveryCard } from "@/components/DeliveryCard";
import { shopsApi } from "@/lib/api/endpoints";
import type { Shop, ShopUpdate } from "@/lib/api/types";
import { useAuth } from "@/lib/context/useAuth";

function errorText(err: unknown, fallback: string) {
  return err instanceof Error ? err.message : fallback;
}

export default function Settings() {
  const { user } = useAuth();
  const [shop, setShop] = useState<Shop | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    shopsApi
      .mine()
      .then(setShop)
      .catch((err: unknown) => setError(errorText(err, "Could not load your shop")));
  }, []);

  if (user && user.role_slug !== "owner") {
    return (
      <div className="max-w-3xl space-y-2">
        <h1 className="text-4xl">Settings</h1>
        <p className="text-sm text-muted-foreground">Only shop owners can change the shop's settings.</p>
      </div>
    );
  }

  return (
    <div className="max-w-3xl space-y-8">
      <header className="space-y-1">
        <h1 className="text-4xl">Settings</h1>
        <p className="text-sm text-muted-foreground">How your shop shows up and works in WhatsApp.</p>
      </header>
      <FormError message={error} />
      {shop && (
        <>
          <OrdersSwitch shop={shop} onSaved={setShop} />
          <DetailsCard shop={shop} onSaved={setShop} />
          <DeliveryCard shop={shop} onSaved={setShop} />
        </>
      )}
    </div>
  );
}

function OrdersSwitch({ shop, onSaved }: { shop: Shop; onSaved: (s: Shop) => void }) {
  const [saving, setSaving] = useState(false);

  async function toggle(open: boolean) {
    setSaving(true);
    try {
      onSaved(await shopsApi.update({ accepting_orders: open }));
      toast.success(open ? "You're taking orders again" : "Orders paused");
    } catch (err) {
      toast.error(errorText(err, "Could not save"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Card>
      <CardContent className="flex items-center justify-between gap-4 pt-6">
        <div className="space-y-1">
          <Label htmlFor="s-open" className="text-base">
            Taking orders
          </Label>
          <p className="text-sm text-muted-foreground">
            Turn this off when you're closed or out of stock. Customers can still browse and chat, but can't check out.
          </p>
        </div>
        <Switch id="s-open" checked={shop.accepting_orders} onCheckedChange={toggle} disabled={saving} />
      </CardContent>
    </Card>
  );
}

function DetailsCard({ shop, onSaved }: { shop: Shop; onSaved: (s: Shop) => void }) {
  const [name, setName] = useState(shop.display_name);
  const [phone, setPhone] = useState(shop.contact_phone);
  const [description, setDescription] = useState(shop.description);
  const [tpin, setTpin] = useState(shop.tpin);
  const [branch, setBranch] = useState(shop.branch_code);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      // Send only what changed, so an empty field that was empty stays as it is.
      const changes: ShopUpdate = {};
      if (name !== shop.display_name) changes.display_name = name;
      if (phone !== shop.contact_phone) changes.contact_phone = phone;
      if (description !== shop.description) changes.description = description;
      if (tpin !== shop.tpin) changes.tpin = tpin;
      if (branch !== shop.branch_code) changes.branch_code = branch;
      onSaved(Object.keys(changes).length ? await shopsApi.update(changes) : shop);
      toast.success("Shop details saved");
    } catch (err) {
      setError(errorText(err, "Could not save"));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="font-display text-xl">Shop details</CardTitle>
        <CardDescription>Your shop link, {shop.slug}, stays the same.</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={onSubmit} className="space-y-4">
          <Field id="s-name" label="Shop name" value={name} onChange={(e) => setName(e.target.value)} required />
          <Field
            id="s-phone"
            label="Contact number"
            inputMode="tel"
            value={phone}
            onChange={(e) => setPhone(e.target.value)}
            hint="Shown to customers who ask how to reach the shop."
          />
          <div className="space-y-1.5">
            <Label htmlFor="s-desc">About the shop</Label>
            <Textarea
              id="s-desc"
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              placeholder="What you sell, where you are, when you open"
            />
            <p className="text-xs text-muted-foreground">The assistant uses this to answer customers' questions.</p>
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field
              id="s-tpin"
              label="ZRA TPIN"
              inputMode="numeric"
              value={tpin}
              onChange={(e) => setTpin(e.target.value)}
              hint="10 digits. Used for Smart Invoice later."
            />
            <Field id="s-branch" label="ZRA branch code" value={branch} onChange={(e) => setBranch(e.target.value)} />
          </div>
          <FormError message={error} />
          <Button type="submit" disabled={saving}>
            {saving ? "Saving" : "Save"}
          </Button>
        </form>
      </CardContent>
    </Card>
  );
}
