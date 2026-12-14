import { useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { AuthShell } from "@/components/brand/AuthShell";
import { Field, FormError } from "@/components/brand/Field";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/lib/context/useAuth";
import { getStoredSession } from "@/lib/api/client";

export default function Login() {
  const { login } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [shop, setShop] = useState(() => getStoredSession()?.shopSlug ?? localStorage.getItem("kantemba360.lastShop") ?? "");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await login(shop, email, password);
      localStorage.setItem("kantemba360.lastShop", shop.trim().toLowerCase());
      const from = (location.state as { from?: string } | null)?.from;
      navigate(from && from !== "/login" ? from : "/dashboard", { replace: true });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Sign-in failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthShell title="Sign in" subtitle="Welcome back to your shop.">
      <form className="space-y-4" onSubmit={onSubmit}>
        <Field
          id="shop"
          label="Shop link"
          placeholder="mama-joys-kitchen"
          autoCapitalize="none"
          autoComplete="organization"
          required
          value={shop}
          onChange={(e) => setShop(e.target.value)}
          hint="The short name you picked when you signed up."
        />
        <Field
          id="email"
          label="Email"
          type="email"
          autoComplete="email"
          required
          value={email}
          onChange={(e) => setEmail(e.target.value)}
        />
        <Field
          id="password"
          label="Password"
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <FormError message={error} />
        <Button type="submit" className="w-full" size="lg" disabled={busy}>
          {busy ? "Signing in…" : "Sign in"}
        </Button>
      </form>
      <div className="flex justify-between text-sm">
        <Link to="/forgot-password" className="font-medium text-lime-deep hover:underline">
          Forgot password?
        </Link>
        <Link to="/signup" className="font-medium text-lime-deep hover:underline">
          Open a new shop
        </Link>
      </div>
    </AuthShell>
  );
}
