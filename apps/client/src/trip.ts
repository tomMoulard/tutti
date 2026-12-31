import { useEffect, useRef } from "react";
import { isUnreachable } from "./api";

/** A login that the user continues outside Tutti. It ends with its screen. */
export function useTrip() {
  const trip = useRef(new AbortController());
  useEffect(() => () => trip.current.abort(), []);
  return {
    start: () => {
      trip.current = new AbortController();
    },
    end: () => trip.current.abort(),
    signal: () => trip.current.signal,
  };
}

/**
 * Asks again after a lost connection. A phone can stop Tutti while a different
 * app is in front, and this does not end the login.
 */
export async function askAgain<T>(signal: AbortSignal, ask: () => Promise<T>): Promise<T> {
  for (;;) {
    try {
      return await ask();
    } catch (e) {
      if (signal.aborted || !isUnreachable(e)) throw e;
      await new Promise((done) => setTimeout(done, 1000));
    }
  }
}
