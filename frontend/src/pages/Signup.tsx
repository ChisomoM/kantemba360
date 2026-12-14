import { useState, type FormEvent } from "react";
import { Link, useNavigate } from "react-router-dom";
import { AuthShell } from "@/components/brand/AuthShell";
import { Field, FormError } from "@/components/brand/Field";
import { Button } from "@/components/ui/button";
import { useAuth } from "@/lib/context/useAuth";

/** Same rule as the API's Slugify, so the suggested link matches. */
function slugify(name: string): string {
  return name
    .toLowerCase()
    .normalize("NFKD")
    .replace(/[̀-ͯ]/g, "")
    .replace(/['’]/g, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 40)
    .replace(/-+$/g, "");
}

export default function Signup() {
  const { signup } = useAuth();
  const navigate = useNavigate();
  const [form, setForm] = useState({
    shop_name: "",
    slug: "",
    first_name: "",
    last_name: "",
    email: "",
    phone: "",
    password: "",
    tpin: "",
  });
  const [slugEdited, setSlugEdited] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const set = (key: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm((f) => ({ ...f, [key]: e.target.value }));

  const slug = slugEdited ? form.slug : slugify(form.shop_name);

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      await signup({ ...form, slug, tpin: form.tpin.trim() || undefined });
      localStorage.setItem("kantemba360.lastShop", slug);
      navigate("/dashboard", { replace: true });
    } catch (err) {
      setError(err instanceof Error ? err.message : "Signup failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <AuthShell title="Open your shop" subtitle="It takes a minute. You can change the details later.">
      <form className="space-y-4" onSubmit={onSubmit}>
        <Field id="shop_name" label="Shop name" required value={form.shop_name} onChange={set("shop_name")} />
        <Field
          id="slug"
          label="Shop link"
          required
          autoCapitalize="none"
          pattern="[a-z0-9]+(-[a-z0-9]+)*"
          minLength={3}
          maxLength={40}
          value={slug}
          onChange={(e) => {
            setSlugEdited(true);
            setForm((f) => ({ ...f, slug: e.target.value.toLowerCase() }));
          }}
          hint="Small letters, numbers and dashes. You use it to sign in."
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <Field id="first_name" label="First name" autoComplete="given-name" required value={form.first_name} onChange={set("first_name")} />
          <Field id="last_name" label="Last name" autoComplete="family-name" value={form.last_name} onChange={set("last_name")} />
        </div>
        <Field
          id="phone"
          label="WhatsApp number"
          type="tel"
          autoComplete="tel"
          placeholder="097 123 4567"
          required
          value={form.phone}
          onChange={set("phone")}
          hint="Your own number. We'll send shop alerts here."
        />
        <Field id="email" label="Email" type="email" autoComplete="email" required value={form.email} onChange={set("email")} />
        <Field
          id="password"
          label="Password"
          type="password"
          autoComplete="new-password"
          minLength={8}
          required
          value={form.password}
          onChange={set("password")}
          hint="At least 8 characters."
        />
        <Field
          id="tpin"
          label="ZRA TPIN (optional)"
          inputMode="numeric"
          pattern="[0-9]{10}"
          value={form.tpin}
          onChange={set("tpin")}
          hint="Needed later for Smart Invoice. You can add it any time."
        />
        <FormError message={error} />
        <Button type="submit" className="w-full" size="lg" disabled={busy}>
          {busy ? "Opening your shop…" : "Open my shop"}
        </Button>
      </form>
      <p className="text-sm text-muted-foreground">
        Already have a shop?{" "}
        <Link to="/login" className="font-medium text-lime-deep hover:underline">
          Sign in
        </Link>
      </p>
    </AuthShell>
  );
}
