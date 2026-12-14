import { useCallback, useEffect, useState, type FormEvent } from "react";
import { ImagePlus, Pencil, Plus, Search, Tags, Trash2, X } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { FormError } from "@/components/brand/Field";
import { catalogApi } from "@/lib/api/endpoints";
import type { Category, Product, ProductInput, VariantInput } from "@/lib/api/types";
import { kwacha, toKwachaInput, toNgwee } from "@/lib/money";
import { cn } from "@/lib/utils";

const selectClass =
  "h-10 w-full rounded-md border border-input bg-background px-3 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring";

function errorText(err: unknown, fallback: string) {
  return err instanceof Error ? err.message : fallback;
}

export default function Products() {
  const [categories, setCategories] = useState<Category[]>([]);
  const [products, setProducts] = useState<Product[]>([]);
  const [total, setTotal] = useState(0);
  const [filter, setFilter] = useState("");
  const [query, setQuery] = useState("");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [editing, setEditing] = useState<Product | "new" | null>(null);
  const [managingCategories, setManagingCategories] = useState(false);

  const loadCategories = useCallback(() => catalogApi.categories().then(setCategories), []);
  const loadProducts = useCallback(async () => {
    setLoading(true);
    try {
      const page = await catalogApi.products({ category_id: filter, q: query, limit: 200 });
      setProducts(page.items);
      setTotal(page.total);
      setError(null);
    } catch (err) {
      setError(errorText(err, "Could not load your products"));
    } finally {
      setLoading(false);
    }
  }, [filter, query]);

  useEffect(() => {
    loadCategories().catch(() => undefined);
  }, [loadCategories]);
  useEffect(() => {
    const t = setTimeout(loadProducts, 250);
    return () => clearTimeout(t);
  }, [loadProducts]);

  function refresh() {
    loadProducts();
    loadCategories().catch(() => undefined);
  }

  async function toggleActive(p: Product) {
    try {
      await catalogApi.updateProduct(p.id, { ...toInput(p), is_active: !p.is_active });
      refresh();
    } catch (err) {
      toast.error(errorText(err, "Could not update the product"));
    }
  }

  const categoryName = (id: string | null) => categories.find((c) => c.id === id)?.name ?? "No category";

  return (
    <div className="max-w-5xl space-y-6">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div className="space-y-1">
          <h1 className="text-4xl">Products</h1>
          <p className="text-sm text-muted-foreground">
            What customers can browse and order in WhatsApp. Hidden products stay here but customers don't see them.
          </p>
        </div>
        <div className="flex gap-2">
          <Button variant="outline" onClick={() => setManagingCategories(true)}>
            <Tags /> Categories
          </Button>
          <Button onClick={() => setEditing("new")}>
            <Plus /> Add product
          </Button>
        </div>
      </header>

      <div className="flex flex-wrap gap-3">
        <div className="relative min-w-[14rem] flex-1">
          <Search className="absolute left-3 top-3 h-4 w-4 text-muted-foreground" />
          <Input className="pl-9" placeholder="Search products" value={query} onChange={(e) => setQuery(e.target.value)} />
        </div>
        <select className={cn(selectClass, "w-auto")} value={filter} onChange={(e) => setFilter(e.target.value)}>
          <option value="">All categories</option>
          {categories.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
          <option value="none">No category</option>
        </select>
      </div>

      <FormError message={error} />

      {!loading && products.length === 0 && !error && (
        <Card>
          <CardContent className="py-10 text-center text-sm text-muted-foreground">
            {query || filter ? "No products match." : "No products yet. Add your first one so customers can order."}
          </CardContent>
        </Card>
      )}

      <ul className="divide-y rounded-lg border bg-card">
        {products.map((p) => (
          <li key={p.id} className="flex items-center gap-4 p-4">
            <div className="h-14 w-14 shrink-0 overflow-hidden rounded-md bg-muted">
              {p.images[0] && <img src={p.images[0].url} alt="" className="h-full w-full object-cover" />}
            </div>
            <div className="min-w-0 flex-1">
              <p className={cn("truncate font-medium", !p.is_active && "text-muted-foreground line-through")}>{p.name}</p>
              <p className="text-sm text-muted-foreground">
                {priceLabel(p)} · {categoryName(p.category_id)}
                {p.variants.length > 0 && ` · ${p.variants.length} options`}
              </p>
            </div>
            <StockBadge p={p} />
            <Switch checked={p.is_active} onCheckedChange={() => toggleActive(p)} aria-label="Show to customers" />
            <Button variant="ghost" size="icon" onClick={() => setEditing(p)} aria-label={`Edit ${p.name}`}>
              <Pencil />
            </Button>
          </li>
        ))}
      </ul>
      {total > products.length && (
        <p className="text-sm text-muted-foreground">
          Showing {products.length} of {total}. Search to find the rest.
        </p>
      )}

      {editing && (
        <ProductDialog
          product={editing === "new" ? null : editing}
          categories={categories}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            refresh();
          }}
        />
      )}
      {managingCategories && (
        <CategoriesDialog
          categories={categories}
          onClose={() => setManagingCategories(false)}
          onChanged={refresh}
        />
      )}
    </div>
  );
}

function priceLabel(p: Product) {
  const prices = p.variants.filter((v) => v.is_active).map((v) => v.price_ngwee);
  if (prices.length === 0) return p.price;
  const lo = Math.min(...prices);
  const hi = Math.max(...prices);
  return lo === hi ? kwacha(lo) : `${kwacha(lo)} to ${kwacha(hi)}`;
}

function StockBadge({ p }: { p: Product }) {
  if (!p.track_stock) return <span className="hidden text-xs text-muted-foreground sm:inline">Stock not counted</span>;
  const low = p.stock_qty <= 3;
  return (
    <span
      className={cn(
        "rounded-full px-2.5 py-0.5 text-xs font-semibold",
        p.stock_qty <= 0 ? "bg-destructive/10 text-destructive" : low ? "bg-amber-100 text-amber-900" : "bg-lime/30 text-pine",
      )}
    >
      {p.stock_qty <= 0 ? "Out of stock" : `${p.stock_qty} in stock`}
    </span>
  );
}

function toInput(p: Product): ProductInput {
  return {
    category_id: p.category_id,
    name: p.name,
    description: p.description,
    price_ngwee: p.price_ngwee,
    track_stock: p.track_stock,
    stock_qty: p.stock_qty,
    is_active: p.is_active,
    variants: p.variants.map((v) => ({
      id: v.id,
      name: v.name,
      price_ngwee: v.price_override ? v.price_ngwee : null,
      stock_qty: v.stock_qty,
      is_active: v.is_active,
    })),
  };
}

interface VariantRow {
  id?: string;
  name: string;
  price: string; // kwacha as typed; empty uses the product price
  stock: string;
}

function ProductDialog({
  product,
  categories,
  onClose,
  onSaved,
}: {
  product: Product | null;
  categories: Category[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [current, setCurrent] = useState<Product | null>(product);
  const [name, setName] = useState(product?.name ?? "");
  const [description, setDescription] = useState(product?.description ?? "");
  const [price, setPrice] = useState(toKwachaInput(product?.price_ngwee || null));
  const [categoryID, setCategoryID] = useState(product?.category_id ?? "");
  const [trackStock, setTrackStock] = useState(product?.track_stock ?? true);
  const [stock, setStock] = useState(String(product?.stock_qty ?? 0));
  const [active, setActive] = useState(product?.is_active ?? true);
  const [variants, setVariants] = useState<VariantRow[]>(
    (product?.variants ?? []).map((v) => ({
      id: v.id,
      name: v.name,
      price: v.price_override ? toKwachaInput(v.price_ngwee) : "",
      stock: String(v.stock_qty),
    })),
  );
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);

  function build(): ProductInput | string {
    if (!name.trim()) return "Give the product a name.";
    const base = price.trim() === "" && variants.length > 0 ? 0 : toNgwee(price);
    if (base === null || (base <= 0 && variants.length === 0)) return "Enter a price in kwacha, for example 25 or 25.50.";
    const stockQty = Number(stock);
    if (trackStock && variants.length === 0 && (!Number.isInteger(stockQty) || stockQty < 0)) return "Stock must be a whole number.";
    const vs: VariantInput[] = [];
    for (const v of variants) {
      if (!v.name.trim()) return "Give every option a name, or remove it.";
      let vp: number | null = null;
      if (v.price.trim() !== "") {
        vp = toNgwee(v.price);
        if (vp === null || vp <= 0) return `Enter a price for ${v.name}, or leave it empty to use the product price.`;
      } else if (base <= 0) {
        return `Enter a price for ${v.name}, or set a product price.`;
      }
      const vs_ = Number(v.stock || "0");
      if (!Number.isInteger(vs_) || vs_ < 0) return `Stock for ${v.name} must be a whole number.`;
      vs.push({ id: v.id, name: v.name.trim(), price_ngwee: vp, stock_qty: vs_ });
    }
    return {
      category_id: categoryID || null,
      name: name.trim(),
      description: description.trim(),
      price_ngwee: base,
      track_stock: trackStock,
      stock_qty: variants.length ? 0 : stockQty || 0,
      is_active: active,
      variants: vs,
    };
  }

  async function onSubmit(e: FormEvent) {
    e.preventDefault();
    const input = build();
    if (typeof input === "string") {
      setError(input);
      return;
    }
    setSaving(true);
    setError(null);
    try {
      if (current) await catalogApi.updateProduct(current.id, input);
      else await catalogApi.createProduct(input);
      toast.success(current ? "Product saved" : "Product added");
      onSaved();
    } catch (err) {
      setError(errorText(err, "Could not save the product"));
    } finally {
      setSaving(false);
    }
  }

  async function onUpload(file: File | undefined) {
    if (!file || !current) return;
    setUploading(true);
    try {
      setCurrent(await catalogApi.uploadImage(current.id, file));
    } catch (err) {
      toast.error(errorText(err, "Could not add the photo"));
    } finally {
      setUploading(false);
    }
  }

  async function onRemoveImage(imageId: string) {
    if (!current) return;
    try {
      setCurrent(await catalogApi.deleteImage(current.id, imageId));
    } catch (err) {
      toast.error(errorText(err, "Could not remove the photo"));
    }
  }

  async function onDelete() {
    if (!current || !window.confirm(`Delete ${current.name}? Past orders keep their details.`)) return;
    try {
      await catalogApi.deleteProduct(current.id);
      toast.success("Product deleted");
      onSaved();
    } catch (err) {
      setError(errorText(err, "Could not delete the product"));
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-xl">
        <DialogHeader>
          <DialogTitle className="font-display text-2xl">{current ? "Edit product" : "Add product"}</DialogTitle>
          <DialogDescription>Customers see the name, price, description and first photo in WhatsApp.</DialogDescription>
        </DialogHeader>
        <form onSubmit={onSubmit} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="p-name">Name</Label>
            <Input id="p-name" value={name} maxLength={120} onChange={(e) => setName(e.target.value)} autoFocus />
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="p-price">Price (K)</Label>
              <Input id="p-price" inputMode="decimal" placeholder="25.00" value={price} onChange={(e) => setPrice(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="p-cat">Category</Label>
              <select id="p-cat" className={selectClass} value={categoryID} onChange={(e) => setCategoryID(e.target.value)}>
                <option value="">No category</option>
                {categories.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.name}
                  </option>
                ))}
              </select>
            </div>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="p-desc">Description</Label>
            <Textarea id="p-desc" rows={3} maxLength={900} value={description} onChange={(e) => setDescription(e.target.value)} />
          </div>

          <div className="flex items-center justify-between rounded-md border p-3">
            <div>
              <p className="text-sm font-medium">Count stock</p>
              <p className="text-xs text-muted-foreground">Customers can't order more than you have.</p>
            </div>
            <Switch checked={trackStock} onCheckedChange={setTrackStock} />
          </div>
          {trackStock && variants.length === 0 && (
            <div className="space-y-1.5">
              <Label htmlFor="p-stock">In stock</Label>
              <Input id="p-stock" inputMode="numeric" value={stock} onChange={(e) => setStock(e.target.value)} />
            </div>
          )}

          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <p className="text-sm font-medium">Options (sizes, flavours)</p>
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => setVariants([...variants, { name: "", price: "", stock: "0" }])}
              >
                <Plus /> Add option
              </Button>
            </div>
            {variants.length > 0 && (
              <p className="text-xs text-muted-foreground">Leave an option's price empty to use the product price.</p>
            )}
            {variants.map((v, i) => (
              <div key={v.id ?? `new-${i}`} className="flex gap-2">
                <Input
                  placeholder="Name, e.g. Large"
                  value={v.name}
                  onChange={(e) => setVariants(variants.map((x, j) => (j === i ? { ...x, name: e.target.value } : x)))}
                />
                <Input
                  className="w-28"
                  placeholder="Price"
                  inputMode="decimal"
                  value={v.price}
                  onChange={(e) => setVariants(variants.map((x, j) => (j === i ? { ...x, price: e.target.value } : x)))}
                />
                {trackStock && (
                  <Input
                    className="w-20"
                    placeholder="Stock"
                    inputMode="numeric"
                    value={v.stock}
                    onChange={(e) => setVariants(variants.map((x, j) => (j === i ? { ...x, stock: e.target.value } : x)))}
                  />
                )}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  aria-label="Remove option"
                  onClick={() => setVariants(variants.filter((_, j) => j !== i))}
                >
                  <X />
                </Button>
              </div>
            ))}
          </div>

          <div className="flex items-center justify-between rounded-md border p-3">
            <p className="text-sm font-medium">Show to customers</p>
            <Switch checked={active} onCheckedChange={setActive} />
          </div>

          <div className="space-y-2">
            <p className="text-sm font-medium">Photos</p>
            {!current && <p className="text-xs text-muted-foreground">Save the product first, then add photos.</p>}
            {current && (
              <div className="flex flex-wrap gap-2">
                {current.images.map((img) => (
                  <div key={img.id} className="relative h-20 w-20 overflow-hidden rounded-md bg-muted">
                    <img src={img.url} alt="" className="h-full w-full object-cover" />
                    <button
                      type="button"
                      onClick={() => onRemoveImage(img.id)}
                      className="absolute right-1 top-1 rounded-full bg-background/90 p-1"
                      aria-label="Remove photo"
                    >
                      <Trash2 className="h-3 w-3" />
                    </button>
                  </div>
                ))}
                <label
                  className={cn(
                    "flex h-20 w-20 cursor-pointer flex-col items-center justify-center gap-1 rounded-md border border-dashed text-xs text-muted-foreground hover:bg-muted",
                    uploading && "pointer-events-none opacity-50",
                  )}
                >
                  <ImagePlus className="h-5 w-5" />
                  {uploading ? "Adding" : "Add photo"}
                  <input
                    type="file"
                    accept="image/jpeg,image/png"
                    className="hidden"
                    onChange={(e) => onUpload(e.target.files?.[0])}
                  />
                </label>
              </div>
            )}
          </div>

          <FormError message={error} />
          <DialogFooter className="gap-2 sm:justify-between">
            {current ? (
              <Button type="button" variant="ghost" className="text-destructive" onClick={onDelete}>
                <Trash2 /> Delete
              </Button>
            ) : (
              <span />
            )}
            <Button type="submit" disabled={saving}>
              {saving ? "Saving" : current ? "Save" : "Add product"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function CategoriesDialog({
  categories,
  onClose,
  onChanged,
}: {
  categories: Category[];
  onClose: () => void;
  onChanged: () => void;
}) {
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
      onChanged();
    } catch (err) {
      setError(errorText(err, "Could not change the categories"));
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="font-display text-2xl">Categories</DialogTitle>
          <DialogDescription>Customers pick a category first when they browse in WhatsApp.</DialogDescription>
        </DialogHeader>
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (name.trim()) run(() => catalogApi.createCategory(name.trim()).then(() => setName("")));
          }}
        >
          <Input placeholder="New category, e.g. Drinks" value={name} maxLength={60} onChange={(e) => setName(e.target.value)} />
          <Button type="submit">Add</Button>
        </form>
        <ul className="divide-y rounded-md border">
          {categories.length === 0 && <li className="p-3 text-sm text-muted-foreground">No categories yet.</li>}
          {categories.map((c) => (
            <li key={c.id} className="flex items-center gap-2 p-3">
              <span className="flex-1 text-sm">
                {c.name} <span className="text-muted-foreground">({c.products})</span>
              </span>
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Rename ${c.name}`}
                onClick={() => {
                  const next = window.prompt("New name", c.name);
                  if (next && next.trim() && next.trim() !== c.name) run(() => catalogApi.renameCategory(c.id, next.trim()));
                }}
              >
                <Pencil />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                aria-label={`Delete ${c.name}`}
                onClick={() => {
                  if (window.confirm(`Delete ${c.name}? Its products stay, with no category.`))
                    run(() => catalogApi.deleteCategory(c.id));
                }}
              >
                <Trash2 />
              </Button>
            </li>
          ))}
        </ul>
        <FormError message={error} />
      </DialogContent>
    </Dialog>
  );
}
