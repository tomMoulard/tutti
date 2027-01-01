import { useEffect, useState } from "react";
import type { Space } from "./gen/tutti/v1/tutti_pb";
import { keptName } from "./kept";
import { focusSpace } from "./shell";

/** True in the app of a phone that tells its Focus. */
export const hasFocus = () => focusSpace.ask !== undefined;

/** Each device has its own Focus, so it keeps the choice itself. */
const followName = () => keptName("follow-focus");
/** The name of the space in the last Focus, and the space that was open before it. */
const lastName = () => keptName("focus-space");
const backName = () => keptName("before-focus");

/** True after the user gave a space to a Focus in the settings of the phone. */
export const knowsFocus = () => localStorage.getItem(lastName()) !== null;

export function useFollowFocus() {
  const [on, setOn] = useState(localStorage.getItem(followName()) === "yes");
  const change = (follow: boolean) => {
    if (follow) localStorage.setItem(followName(), "yes");
    else for (const name of [followName(), lastName(), backName()]) localStorage.removeItem(name);
    setOn(follow);
    focusSpace.ask?.();
  };
  return { on, change };
}

/** Opens the space of each new Focus, and after its end the one from before. */
export function useFocusSpace(spaces: Space[], openId: string, go: (spaceId: string) => void) {
  useEffect(() => {
    focusSpace.onChange = (name) => {
      const isFollowing = localStorage.getItem(followName()) === "yes";
      const last = localStorage.getItem(lastName()) ?? "";
      if (!isFollowing || name === last || spaces.length === 0) return;
      localStorage.setItem(lastName(), name);
      const space = spaces.find((s) => s.name.toLowerCase() === name.trim().toLowerCase());
      const before = localStorage.getItem(backName());
      if (space && before === null) localStorage.setItem(backName(), openId);
      if (!name) localStorage.removeItem(backName());
      const next = name ? space?.id : (before ?? undefined);
      if (next !== undefined && next !== openId) go(next);
    };
    return () => {
      focusSpace.onChange = undefined;
    };
  });
  const isReady = spaces.length > 0;
  useEffect(() => {
    if (isReady) focusSpace.ask?.();
  }, [isReady]);
}
