import { create } from "@bufbuild/protobuf";
import { type ReactNode, useState } from "react";
import { useWindowDimensions } from "react-native";
import { Agents, Logs, OwnCSS, Webhooks, webhooksText } from "./AdvancedSheets";
import { AssistantDetails } from "./AssistantDetails";
import { useLive } from "./api";
import { ConfigEditor } from "./ConfigEditor";
import {
  ChangeKind,
  type Chat,
  type GetSettingsResponse,
  type Profile,
  ProfileSchema,
  type Settings,
} from "./gen/tutti/v1/tutti_pb";
import { Plus } from "./icons";
import {
  Button,
  Card,
  Column,
  ErrorText,
  Folded,
  ListRow,
  OptionRow,
  Row,
  Section,
  SwitchRow,
  T,
} from "./kit";
import { useUser } from "./Login";
import { ProfileSheet } from "./ProfileSheet";
import type { SetOptions } from "./Settings";
import { useSpaces } from "./Spaces";
import { keepsData, setKeepsData } from "./saved";

type Common = { settings: Settings; set: SetOptions };

/** The options as a file, the profiles, and what other programs can do. */
export function AdvancedPage(
  props: Common & {
    current: GetSettingsResponse;
    chats: Chat[];
    error?: string;
    /** On a phone, the header has no space for it. */
    reset?: ReactNode;
  },
) {
  const phone = useWindowDimensions().width < 600;
  const file = <ConfigEditor settings={props.settings} chats={props.chats} />;
  if (phone)
    return (
      <Column gap={20}>
        <ErrorText text={props.error} />
        <Profiles />
        {file}
        <Section title="More">
          <Card>
            <WebhooksRow />
          </Card>
        </Section>
        <AssistantDetails {...props} />
        <DeviceOptions {...props} />
        <Folded>
          <NewProfile />
          {props.reset}
        </Folded>
      </Column>
    );
  return (
    <>
      <Column width={432} grow={1.2}>
        <ErrorText text={props.error} />
        {file}
      </Column>
      <Column width={360}>
        <Profiles />
        <Scripts {...props} />
        <UnderTheHood />
        <AssistantDetails {...props} />
        <DeviceOptions {...props} />
      </Column>
    </>
  );
}

/** What few people change: the copy of the messages on this device, and a lock without its face and its finger. */
function DeviceOptions(props: Common & { current: GetSettingsResponse }) {
  const { hasPassphrase, unlocked } = props.current;
  const [copies, setCopies] = useState(keepsData);
  return (
    <Section title="On this device">
      <Card>
        <SwitchRow
          title="Keep a copy on this device"
          subtitle="Chats open faster, and you can read and write without a connection"
          on={copies}
          onChange={(on) => {
            setCopies(on);
            void setKeepsData(on);
          }}
        />
        {hasPassphrase && (
          <SwitchRow
            title="Open Tutti with the passphrase only"
            subtitle={unlocked ? undefined : "Unlock the hidden chats to change it"}
            disabled={!unlocked}
            on={props.settings.lockPassphraseOnly}
            onChange={(lockPassphraseOnly) => props.set({ lockPassphraseOnly })}
          />
        )}
      </Card>
    </Section>
  );
}

function Profiles() {
  const phone = useWindowDimensions().width < 600;
  const { spaces } = useSpaces();
  const { data, error } = useLive("profiles", [ChangeKind.DIRECTORY], (hub) => hub.listProfiles({}));
  const [edit, setEdit] = useState<Profile>();
  const profiles = data?.profiles ?? [];
  const whenOn = (p: Profile) =>
    p.spaceId
      ? `When you are in ${spaces.find((s) => s.id === p.spaceId)?.name ?? "its space"}`
      : "You turn it on";
  return (
    <Section
      title="Profiles"
      note={phone ? undefined : "A profile is a full set of values that turns on with a space, or by hand."}
    >
      <ErrorText text={error} />
      {profiles.length > 0 && (
        <Card>
          {profiles.map((p) => (
            <ListRow
              key={p.id}
              title={p.name}
              subtitle={whenOn(p)}
              right={
                p.on && (
                  <T size={14} weight="medium">
                    On now
                  </T>
                )
              }
              opens={!p.on}
              onPress={() => setEdit(p)}
            />
          ))}
        </Card>
      )}
      {!phone && <NewProfile />}
      {edit && <ProfileSheet profile={edit} others={profiles} onClose={() => setEdit(undefined)} />}
    </Section>
  );
}

function NewProfile() {
  const { data } = useLive("profiles", [ChangeKind.DIRECTORY], (hub) => hub.listProfiles({}));
  const [profile, setProfile] = useState<Profile>();
  return (
    <Row>
      <Button
        space="roomy"
        label="New profile"
        icon={Plus}
        onPress={() => setProfile(create(ProfileSchema))}
      />
      {profile && (
        <ProfileSheet profile={profile} others={data?.profiles ?? []} onClose={() => setProfile(undefined)} />
      )}
    </Row>
  );
}

function Scripts(props: Common) {
  return (
    <Section title="For your scripts">
      <Card>
        <ApiRow {...props} />
        <CommandRow {...props} />
        <WebhooksRow />
        <McpRow {...props} />
        {props.settings.mcp && <AgentsRow />}
        <CssRow {...props} />
      </Card>
    </Section>
  );
}

function UnderTheHood() {
  const { admin } = useUser() ?? {};
  if (!admin) return null;
  return (
    <Section title="Under the hood">
      <Card>
        <LogsRow />
      </Card>
    </Section>
  );
}

const ApiRow = ({ settings, set }: Common) => (
  <SwitchRow
    title="API"
    subtitle="At the address of your Tutti server"
    on={!settings.noApi}
    onChange={(on) => set({ noApi: !on })}
  />
);

const CommandRow = ({ settings, set }: Common) => (
  <SwitchRow
    title="Command line"
    subtitle="tutti send, tutti search"
    on={!settings.noCommandLine}
    onChange={(on) => set({ noCommandLine: !on })}
  />
);

const McpRow = ({ settings, set }: Common) => (
  <SwitchRow
    title="MCP server"
    subtitle="Lets other agents ask Tutti"
    on={settings.mcp}
    onChange={(mcp) => set({ mcp })}
  />
);

function WebhooksRow() {
  const [open, setOpen] = useState(false);
  const { data, error, reload } = useLive("webhooks", [], (hub) => hub.listWebhooks({}));
  const webhooks = data?.webhooks ?? [];
  return (
    <>
      <ListRow title="Webhooks" subtitle={webhooksText(webhooks)} opens onPress={() => setOpen(true)} />
      {open && (
        <Webhooks webhooks={webhooks} error={error} onChange={reload} onClose={() => setOpen(false)} />
      )}
    </>
  );
}

function AgentsRow() {
  const [open, setOpen] = useState(false);
  const { data, error, reload } = useLive("agents", [], (hub) => hub.listAgents({}));
  const agents = data?.agents ?? [];
  return (
    <>
      <ListRow
        title="Agents"
        subtitle={agents.map((a) => a.name).join(", ") || "None"}
        opens
        onPress={() => setOpen(true)}
      />
      {open && <Agents agents={agents} error={error} onChange={reload} onClose={() => setOpen(false)} />}
    </>
  );
}

function CssRow(props: Common) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <OptionRow title="Your own CSS">
        <Button
          kind="quiet"
          space="roomy"
          label="Edit"
          hint="Edit your own CSS"
          onPress={() => setOpen(true)}
        />
      </OptionRow>
      {open && <OwnCSS css={props.settings.css} onClose={() => setOpen(false)} />}
    </>
  );
}

function LogsRow() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <OptionRow title="Logs" subtitle="Without message text">
        <Button kind="quiet" space="roomy" label="Open" hint="Open the logs" onPress={() => setOpen(true)} />
      </OptionRow>
      {open && <Logs onClose={() => setOpen(false)} />}
    </>
  );
}
