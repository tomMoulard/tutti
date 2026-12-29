// The names of the values that this device keeps, and the user of the device.

let owner = "";
/**
 * Separates the choices of the users of one device. The first user keeps the
 * names from before the accounts.
 */
export const keepFor = (user: { id: string; admin: boolean }) => {
  owner = user.admin ? "" : `${user.id}-`;
};

/** The name of a value that this device keeps for the user. */
export const keptName = (name: string) => `tutti-${owner}${name}`;

/** Removes all that this device keeps for the user, and nothing of the others. */
export function forgetKept() {
  if (typeof localStorage === "undefined") return;
  for (const name of Object.keys(localStorage)) {
    // The ID of a different user is a UUID after the first word.
    const mine = owner ? name.startsWith(`tutti-${owner}`) : /^tutti-(?![0-9a-f]{8}-[0-9a-f]{4}-)/.test(name);
    if (mine) localStorage.removeItem(name);
  }
}

export type LastUser = { id: string; name: string; admin: boolean };
const userName = "tutti-user";

/** The user who is logged in on this device, to open Tutti without a connection. */
export function lastUser(): LastUser | undefined {
  try {
    return JSON.parse(localStorage.getItem(userName) ?? "") as LastUser;
  } catch {
    return undefined; // Nobody, or the device has no such storage.
  }
}

export function setLastUser(user?: LastUser) {
  if (typeof localStorage === "undefined") return;
  if (user)
    localStorage.setItem(userName, JSON.stringify({ id: user.id, name: user.name, admin: user.admin }));
  else localStorage.removeItem(userName);
}
