/** Formats ngwee as kwacha, e.g. 125050 -> "K1,250.50". */
export function kwacha(ngwee: number): string {
  const sign = ngwee < 0 ? "-" : "";
  const abs = Math.abs(ngwee);
  const whole = Math.floor(abs / 100).toLocaleString("en-ZM");
  return `${sign}K${whole}.${String(abs % 100).padStart(2, "0")}`;
}

/** Reads a kwacha amount typed by a person ("25", "K1,250.50") into ngwee, or null. */
export function toNgwee(text: string): number | null {
  const clean = text.replace(/[kK,\s]/g, "");
  if (!/^\d+(\.\d{1,2})?$/.test(clean)) return null;
  const [whole, frac = ""] = clean.split(".");
  return Number(whole) * 100 + Number(frac.padEnd(2, "0"));
}

/** Shows ngwee as plain kwacha for an input box, e.g. 2500 -> "25.00". */
export function toKwachaInput(ngwee: number | null | undefined): string {
  if (ngwee === null || ngwee === undefined) return "";
  return (ngwee / 100).toFixed(2);
}
