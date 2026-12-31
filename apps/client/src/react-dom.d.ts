// What the client takes from react-dom. The package has no types.
declare module "react-dom" {
  /** Draws the children in a different place of the page. */
  export function createPortal(
    children: import("react").ReactNode,
    place: Element,
  ): import("react").ReactPortal;
  /** Draws the changes of the callback before it returns. */
  export function flushSync(change: () => void): void;
}
