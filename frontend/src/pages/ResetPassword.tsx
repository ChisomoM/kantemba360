import { useState, type FormEvent } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { AuthShell } from "@/components/brand/AuthShell";
import { Field, FormError } from "@/components/brand/Field";
import { Button } from "@/components/ui/button";
import { authApi } from "@/lib/api/endpoints";

export default function ResetPassword() {
  const [params] = useSearchParams();
  const token = params.get("token") ?? "";
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [done, setDone] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    if (password !== confirm) {
      setError("The two passwords don't match");
      return;
    }
    setError(null);
    setBusy(true);
    try {
      await authApi.resetPassword(token, password);
      setDone(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Reset failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthShell title="Choose a new password">
      {!token ? (
        <FormError message="This reset link is incomplete. Ask for a new one." />
      ) : done ? (
        <p className="rounded-md bg-lime-50 px-4 py-3 text-sm">
          Your password is changed and other devices are signed out.
        </p>
      ) : (
        <form className="space-y-4" onSubmit={onSubmit}>
          <Field id="password" label="New password" type="password" autoComplete="new-password" minLength={8} required value={password} onChange={(e) => setPassword(e.target.value)} />
          <Field id="confirm" label="Type it again" type="password" autoComplete="new-password" minLength={8} required value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          <FormError message={error} />
          <Button type="submit" className="w-full" size="lg" disabled={busy}>
            {busy ? "Saving…" : "Save new password"}
          </Button>
        </form>
      )}
      <Link to={done ? "/login" : "/forgot-password"} className="text-sm font-medium text-lime-deep hover:underline">
        {done ? "Sign in" : "Ask for a new link"}
      </Link>
    </AuthShell>
  );
}
