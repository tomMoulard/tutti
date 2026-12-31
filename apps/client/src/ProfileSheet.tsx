import { useState } from "react";
import { api } from "./api";
import type { Profile } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, Field, OptionRow, Select, Sheet, SheetButtons, T } from "./kit";
import { useSpaces } from "./Spaces";

/** The name of a profile, and when it is on. A profile without an ID is new. */
export function ProfileSheet(props: { profile: Profile; others: Profile[]; onClose: () => void }) {
  const { profile, onClose } = props;
  const { spaces, change, error } = useSpaces();
  const [name, setName] = useState(profile.name);
  const [spaceId, setSpaceId] = useState(profile.spaceId);
  const free = spaces.filter((s) => !props.others.some((p) => p.id !== profile.id && p.spaceId === s.id));
  const isOld = profile.id !== "";
  const byHand = isOld && profile.spaceId === "";
  const save = () => change(() => api.saveProfile({ profile: { ...profile, name, spaceId } }), onClose);
  return (
    <Sheet title={profile.name || "New profile"} onClose={onClose}>
      <Field
        label="Name"
        placeholder="Holidays"
        maxLength={60}
        autoFocus={!isOld}
        value={name}
        onChangeText={setName}
        onSubmitEditing={() => name.trim() && save()}
      />
      <Card>
        <OptionRow title="Turns on">
          <Select
            label="Turns on"
            value={spaceId}
            onChange={setSpaceId}
            options={[
              { label: "By hand", value: "" },
              ...free.map((s) => ({ label: `When you are in ${s.name}`, value: s.id })),
            ]}
          />
        </OptionRow>
      </Card>
      <T size={14} muted>
        {isOld
          ? "While the profile is on, each change of a setting belongs to it. The other settings come back when it turns off."
          : "It starts with your settings of now. While it is on, each change of a setting belongs to it."}{" "}
        The lock, the times to keep messages, and the switches for your scripts are the same in each profile.
      </T>
      <ErrorText text={error} />
      <SheetButtons>
        {isOld && (
          <Button
            kind="quiet"
            danger
            label="Delete"
            hint="Delete the profile"
            onPress={() => change(() => api.deleteProfile({ profileId: profile.id }), onClose)}
          />
        )}
        {byHand && (
          <Button
            label={profile.on ? "Turn off" : "Turn on"}
            onPress={() => change(() => api.useProfile({ profileId: profile.on ? "" : profile.id }), onClose)}
          />
        )}
        <Button kind="solid" label="Save" disabled={!name.trim()} onPress={save} />
      </SheetButtons>
    </Sheet>
  );
}
