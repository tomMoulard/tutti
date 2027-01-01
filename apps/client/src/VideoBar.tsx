import { useEffect, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { lengthText } from "./files";
import { Pause, Play, Sound, SoundOff } from "./icons";
import { IconButton, Range, T } from "./kit";

const changes = ["timeupdate", "play", "pause", "loadedmetadata", "durationchange", "volumechange", "seeked"];

export const playOrPause = (video: HTMLVideoElement) =>
  void (video.paused ? video.play().catch(() => undefined) : video.pause());

/** Goes some seconds on, or back. */
export const skip = (video: HTMLVideoElement, seconds: number) => {
  const end = Number.isFinite(video.duration) ? video.duration : Number.POSITIVE_INFINITY;
  video.currentTime = Math.min(Math.max(video.currentTime + seconds, 0), end);
};

/** The controls of the open video: play, its position, and its sound. */
export function VideoBar(props: { video: HTMLVideoElement }) {
  const { video } = props;
  const phone = useWindowDimensions().width < 600;
  const [, draw] = useState({});
  useEffect(() => {
    const again = () => draw({});
    for (const name of changes) video.addEventListener(name, again);
    return () => {
      for (const name of changes) video.removeEventListener(name, again);
    };
  }, [video]);
  // The browser knows the length of some videos only at their end.
  const total = Number.isFinite(video.duration) ? video.duration : video.currentTime;
  return (
    <View
      style={{
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        paddingTop: 8,
        paddingHorizontal: phone ? 12 : 20,
      }}
    >
      <IconButton
        label={video.paused ? "Play" : "Pause"}
        icon={video.paused ? Play : Pause}
        onPress={() => playOrPause(video)}
      />
      <T size={13}>{lengthText(video.currentTime * 1000)}</T>
      <View style={{ flex: 1, minWidth: 0 }}>
        <Range
          label="Position in the video"
          text={lengthText(video.currentTime * 1000)}
          value={video.currentTime}
          from={0}
          to={total}
          step={0.1}
          width="100%"
          onChange={(at) => {
            video.currentTime = at;
          }}
        />
      </View>
      <T size={13} muted>
        {lengthText(total * 1000)}
      </T>
      <IconButton
        label={video.muted ? "Turn the sound on" : "Turn the sound off"}
        icon={video.muted ? SoundOff : Sound}
        onPress={() => {
          video.muted = !video.muted;
        }}
      />
    </View>
  );
}
