import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { kwacha } from "@/lib/money";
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
            <CardDescription>
              What customers see in WhatsApp. Change these under{" "}
              <Link to="/dashboard/settings" className="font-medium text-lime-deep underline-offset-4 hover:underline">
                Settings
              </Link>
              .
            </CardDescription>
          </CardHeader>
          <CardContent>
            <dl className="grid gap-5 sm:grid-cols-2">
              <Detail label="Shop link" value={shop.slug} />
              <Detail label="Contact number" value={shop.contact_phone} />
              <Detail label="Currency" value={shop.currency} />
              <Detail
                label="Orders"
                value={shop.accepting_orders ? "Taking orders" : "Paused: customers are told you're not taking orders"}
              />
              <Detail label="ZRA TPIN" value={shop.tpin} />
              <Detail label="Delivery" value={deliverySummary(shop)} />
            </dl>
          </CardContent>
        </Card>
      )}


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
