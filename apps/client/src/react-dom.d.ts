// The one function that the client takes from react-dom. The package has no types.
declare module "react-dom" {
  /** Draws the changes of the callback before it returns. */
  export function flushSync(change: () => void): void;
}
