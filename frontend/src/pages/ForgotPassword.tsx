import { useState, type FormEvent } from "react";
import { Link } from "react-router-dom";
import { AuthShell } from "@/components/brand/AuthShell";
import { Field, FormError } from "@/components/brand/Field";
import { Button } from "@/components/ui/button";
import { authApi } from "@/lib/api/endpoints";

export default function ForgotPassword() {
  const [shop, setShop] = useState(() => localStorage.getItem("kantemba360.lastShop") ?? "");
  const [email, setEmail] = useState("");
  const [sent, setSent] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await authApi.forgotPassword(shop.trim().toLowerCase(), email.trim());
      setSent(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong");
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthShell title="Reset your password" subtitle="We'll email you a link to choose a new one.">
      {sent ? (
        <p className="rounded-md bg-lime-50 px-4 py-3 text-sm">
          If that email belongs to this shop, a reset link is on its way. It works for one hour.
        </p>
      ) : (
        <form className="space-y-4" onSubmit={onSubmit}>
          <Field id="shop" label="Shop link" autoCapitalize="none" required value={shop} onChange={(e) => setShop(e.target.value)} />
          <Field id="email" label="Email" type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
          <FormError message={error} />
          <Button type="submit" className="w-full" size="lg" disabled={busy}>
            {busy ? "Sending…" : "Send reset link"}
          </Button>
        </form>
      )}
      <Link to="/login" className="text-sm font-medium text-lime-deep hover:underline">
        Back to sign in
      </Link>
    </AuthShell>
  );
}
