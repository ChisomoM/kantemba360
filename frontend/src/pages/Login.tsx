import { useState, type FormEvent } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { AuthShell } from "@/components/brand/AuthShell";
import { Field, FormError } from "@/components/brand/Field";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/lib/context/useAuth";
import { getStoredSession } from "@/lib/api/client";
import { authApi } from "@/lib/api/endpoints";

type Mode = "password" | "whatsapp";

export default function Login() {
  const { login, loginWithCode } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [mode, setMode] = useState<Mode>("password");
  const [shop, setShop] = useState(() => getStoredSession()?.shopSlug ?? localStorage.getItem("kantemba360.lastShop") ?? "");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [phone, setPhone] = useState("");
  const [code, setCode] = useState("");
  const [codeSent, setCodeSent] = useState(false);
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  function done() {
    localStorage.setItem("kantemba360.lastShop", shop.trim().toLowerCase());
    const from = (location.state as { from?: string } | null)?.from;
    navigate(from && from !== "/login" ? from : "/dashboard", { replace: true });
  }

  async function run(action: () => Promise<void>) {
    setError(null);
    setBusy(true);
    try {
      await action();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Sign-in failed");
    } finally {
      setBusy(false);
    }
  }

  function onPassword(e: FormEvent) {
    e.preventDefault();
    run(async () => {
      await login(shop, email, password);
      done();
    });
  }

  function onSendCode(e?: FormEvent) {
    e?.preventDefault();
    run(async () => {
      await authApi.requestWhatsAppCode(shop.trim().toLowerCase(), phone.trim());
      setCodeSent(true);
      setCode("");
      setNotice("If this number is on the shop's team, a 6-digit code is on its way in WhatsApp. It works for 10 minutes.");
    });
  }

  function onCode(e: FormEvent) {
    e.preventDefault();
    run(async () => {
      await loginWithCode(shop, phone, code);
      done();
    });
  }

  function switchMode(next: Mode) {
    setMode(next);
    setError(null);
    setNotice(null);
    setCodeSent(false);
  }

  const shopField = (
    <Field
      id="shop"
      label="Shop link"
      placeholder="mama-joys-kitchen"
      autoCapitalize="none"
      autoComplete="organization"
      required
      disabled={codeSent}
      value={shop}
      onChange={(e) => setShop(e.target.value)}
      hint="The short name you picked when you signed up."
    />
  );

  return (
    <AuthShell title="Sign in" subtitle="Welcome back to your shop.">
      {mode === "password" ? (
        <form className="space-y-4" onSubmit={onPassword}>
          {shopField}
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
          <Button type="button" variant="outline" className="w-full" onClick={() => switchMode("whatsapp")}>
            Get a code on WhatsApp instead
          </Button>
        </form>
      ) : (
        <form className="space-y-4" onSubmit={codeSent ? onCode : onSendCode}>
          {shopField}
          <Field
            id="phone"
            label="WhatsApp number"
            type="tel"
            placeholder="097 123 4567"
            autoComplete="tel"
            required
            disabled={codeSent}
            value={phone}
            onChange={(e) => setPhone(e.target.value)}
            hint="The number saved on your team profile."
          />
          {codeSent && (
            <>
              {notice && <p className="text-sm text-muted-foreground">{notice}</p>}
              <Field
                id="code"
                label="Code"
                inputMode="numeric"
                autoComplete="one-time-code"
                maxLength={6}
                placeholder="123456"
                required
                value={code}
                onChange={(e) => setCode(e.target.value.replace(/\D/g, ""))}
              />
            </>
          )}
          <FormError message={error} />
          <Button type="submit" className="w-full" size="lg" disabled={busy}>
            {codeSent ? (busy ? "Signing in…" : "Sign in") : busy ? "Sending…" : "Send me a code"}
          </Button>
          {codeSent && (
            <div className="flex justify-between text-sm">
              <button type="button" className="font-medium text-lime-deep hover:underline" onClick={() => switchMode("whatsapp")}>
                Change number
              </button>
              <button type="button" className="font-medium text-lime-deep hover:underline" disabled={busy} onClick={() => onSendCode()}>
                Send a new code
              </button>
            </div>
          )}
          <Button type="button" variant="outline" className="w-full" onClick={() => switchMode("password")}>
            Use email and password instead
          </Button>
        </form>
      )}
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
