import type { DeviceContact } from "./shell";

type Line = { name: string; params: string; value: string };

/** Splits "item1.TEL;TYPE=CELL:+33..." at the first colon that has no quotes around it. */
function readLine(text: string): Line | undefined {
  const m = /^((?:"[^"]*"|[^":])*):(.*)$/s.exec(text);
  if (!m) return undefined;
  const [head = "", ...params] = (m[1] ?? "").split(";");
  return {
    name: head.replace(/^.*\./, "").toUpperCase(),
    params: params.join(";").toUpperCase(),
    value: m[2] ?? "",
  };
}

const isQuoted = (text: string) => /^[^:]*QUOTED-PRINTABLE/i.test(text);

/**
 * Joins the parts of a long line. Version 2.1 also has a form with "=" at the end. A photo has
 * thousands of parts, so they stay apart until the line is complete.
 */
function joinLines(text: string): string[] {
  const out: string[][] = [];
  for (const line of text.split(/\r\n|\n|\r/)) {
    const parts = out.at(-1);
    const end = parts?.at(-1);
    if (end?.endsWith("=") && isQuoted(parts?.[0] ?? ""))
      parts?.splice(-1, 1, end.slice(0, -1), line.trimStart());
    else if (parts && /^[ \t]/.test(line)) parts.push(line.slice(1));
    else out.push([line]);
  }
  return out.map((parts) => parts.join(""));
}

function decode(line: Line): string {
  if (!line.params.includes("QUOTED-PRINTABLE")) return line.value;
  const parts = line.value.split(/=([0-9A-F]{2})/i);
  const bytes = parts.flatMap((p, i) =>
    i % 2 ? [Number.parseInt(p, 16)] : [...new TextEncoder().encode(p)],
  );
  return toText(new Uint8Array(bytes));
}

/** Old address books do not write UTF-8. */
function toText(bytes: Uint8Array): string {
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    return new TextDecoder("windows-1252").decode(bytes);
  }
}

const plain = (value: string) => value.replace(/\\n/gi, " ").replace(/\\(.)/g, "$1").trim();
/** The parts of a value with ";" between them. */
const parts = (value: string) => value.split(/(?<!\\);/).map(plain);

/**
 * Reads the names, the phone numbers, and the email addresses of a vCard file,
 * in the versions 2.1, 3, and 4. The photo is
 * base64. Nothing else of the file leaves this device.
 */
export function readCards(data: ArrayBuffer): DeviceContact[] {
  const out: DeviceContact[] = [];
  let card: DeviceContact | undefined;
  let other = "";
  for (const text of joinLines(toText(new Uint8Array(data)))) {
    const line = readLine(text);
    if (!line) continue;
    const value = decode(line);
    switch (line.name) {
      case "BEGIN":
        card = { name: "", phones: [], emails: [] };
        other = "";
        break;
      case "FN":
        if (card) card.name ||= plain(value);
        break;
      case "N": {
        const [last, first, middle] = parts(value);
        other = [first, middle, last].filter(Boolean).join(" ") || other;
        break;
      }
      case "ORG":
        other ||= parts(value)[0] ?? "";
        break;
      case "TEL":
        card?.phones.push(plain(value).replace(/^tel:/i, "").replace(/;.*$/, ""));
        break;
      case "EMAIL":
        card?.emails.push(plain(value).replace(/^mailto:/i, ""));
        break;
      case "PHOTO":
        // A photo can also be an address on the internet. Tutti does not open it.
        if (card && /ENCODING=B|^BASE64|;BASE64/.test(line.params) && value)
          card.photo = value.replace(/\s/g, "");
        else if (card && /^data:[^,]*;base64,/i.test(value)) card.photo = value.slice(value.indexOf(",") + 1);
        break;
      case "END":
        if (card) out.push({ ...card, name: card.name || other });
        card = undefined;
    }
  }
  return out;
}
