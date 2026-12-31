// The options in the menu of the thing that they change. Each change offers the way back.
import { useContext, useState } from "react";
import { useWindowDimensions, View } from "react-native";
import { api, useAction } from "./api";
import { type Chat, type Message, type NetworkRules, ReplyBy } from "./gen/tutti/v1/tutti_pb";
import { type Icon, Next, Refresh, Thread } from "./icons";
import {
  type Anchor,
  ErrorText,
  ListRow,
  MenuLine,
  MenuRow,
  MenuSwitch,
  MenuTitle,
  NewLine,
  Popover,
  useAnchor,
} from "./kit";
import { LanguageSheet } from "./LanguageSheet";
import { languages, noTranslation, ownName, readLanguages } from "./languages";
import { PrefsContext, useChatOf, usePrefs } from "./prefs";
import { failOptions, withRule } from "./Rules";
import { useTheme } from "./theme";
import type { Translated } from "./translate";
import { changeChatHere, changeHere, offerUndo } from "./undo";

export type Run = ReturnType<typeof useAction>["run"];
type Menu = { anchor: Anchor; run: Run; onClose: () => void };

/** True when the window has space for a thread beside its chat. */
export const useFitsBeside = () => useWindowDimensions().width >= 1220;

/** The line above the new messages, with the option for its end. */
export function NewMessages(props: { count: number; day?: string; below?: number }) {
  const { run, error } = useAction();
  const { newLineStays } = usePrefs();
  const menu = useAnchor();
  const choice = (label: string, done: string, stays: boolean) => (
    <MenuRow
      label={label}
      selected={newLineStays === stays}
      onPress={() => {
        menu.close();
        void run(() => changeHere(done, () => ({ newLineStays: stays })));
      }}
    />
  );
  return (
    <>
      <NewLine {...props} menu={menu} />
      {menu.anchor && (
        <Popover anchor={menu.anchor} label="The line “New”" width={240} onClose={menu.close}>
          <MenuTitle text="This line goes away" />
          {choice("When I answer", "The line goes away when you answer", false)}
          {choice("When I leave the chat", "The line goes away when you leave the chat", true)}
        </Popover>
      )}
      <ErrorText text={error} />
    </>
  );
}

/** True when a thread opens beside its chat, and not in its place. */
export const useThreadBeside = () => {
  const { threadsFull } = usePrefs();
  return useFitsBeside() && !threadsFull;
};

/** A row in the menu of a message, with options that open beside it. */
function MenuOpener(props: { icon: Icon; title: string; menu: ReturnType<typeof useAnchor> }) {
  const { menu, ...row } = props;
  return (
    <View ref={menu.ref}>
      <ListRow opens {...row} onPress={menu.open} />
    </View>
  );
}

/** What the user can do with a thread, in the menu of its first message. */
export function ThreadOptions(props: {
  message: Message;
  /** The thread has its own place, and is not only a part of the chat. */
  opens: boolean;
  run: Run;
  onDone: () => void;
}) {
  const { message: m, run, onDone } = props;
  const menu = useAnchor();
  const { threadsFull, quotesInChat } = usePrefs();
  const choosesPlace = useFitsBeside() && props.opens;
  const followed = m.thread?.followed ?? false;
  const follow = (on: boolean) => api.followThread({ messageId: m.id, follow: on });
  const choose = (change: () => Promise<unknown>) => {
    onDone();
    void run(change);
  };
  const place = (label: string, full: boolean) => (
    <MenuRow
      label={label}
      selected={threadsFull === full}
      onPress={() =>
        choose(() => changeHere(`Threads ${label.toLowerCase()}`, () => ({ threadsFull: full })))
      }
    />
  );
  return (
    <>
      <MenuOpener icon={Thread} title="Options of this thread" menu={menu} />
      {menu.anchor && (
        <Popover anchor={menu.anchor} label="Options of this thread" width={300} onClose={menu.close}>
          <MenuSwitch
            label="Follow this thread"
            detail="New replies show in Threads"
            on={followed}
            onChange={(on) =>
              choose(async () => {
                await follow(on);
                const text = on ? "You follow this thread" : "You no longer follow this thread";
                offerUndo({ text, always: true, run: () => follow(followed) });
              })
            }
          />
          {choosesPlace && (
            <>
              <MenuLine />
              {place("Open beside the chat", false)}
              {place("Open in the place of the chat", true)}
            </>
          )}
          {m.thread?.fromQuotes && (
            <>
              <MenuLine />
              <MenuSwitch
                label="Build threads from quotes"
                detail="WhatsApp, SMS, Telegram and others"
                on={!quotesInChat}
                onChange={(on) =>
                  choose(() =>
                    changeHere(
                      on ? "Tutti builds threads from quotes" : "The quotes stay in the chat",
                      () => ({
                        quotesInChat: !on,
                      }),
                    ),
                  )
                }
              />
            </>
          )}
        </Popover>
      )}
    </>
  );
}

/** The options of the translations, on a message that is one. */
export function TranslationMenu(
  props: Menu & {
    translation: Translated;
    teamId?: string;
    /** The message shows the translation now, and not the original. */
    shown: boolean;
    onPress: () => void;
    onInto?: (language: string) => unknown;
  },
) {
  const { run, onClose, shown, onPress, onInto } = props;
  const { from } = props.translation;
  const { languages: read, translateInto } = usePrefs();
  const chat = useChatOf(props.teamId);
  const own = chat?.options?.translateInto;
  const chatWithOwn = own && own !== noTranslation ? chat : undefined;
  const into = (chatWithOwn && own) || translateInto;
  const t = useTheme();
  const [selects, setSelects] = useState(false);
  const change = (language: string) =>
    chatWithOwn
      ? changeChatHere(`Tutti translates this chat into ${ownName(language)}`, chatWithOwn, {
          translateInto: language,
        })
      : changeHere(`Tutti translates into ${ownName(language)}`, () => ({ translateInto: language }));
  const canStop = languages.some((l) => l.name === from) && !read.includes(from);
  if (selects)
    return (
      <LanguageSheet
        title="Translate into"
        selected={[into]}
        onPick={(language) => {
          onClose();
          onInto?.(language);
          void run(() => change(language));
        }}
        onClose={onClose}
      />
    );
  return (
    <Popover anchor={props.anchor} label="Options of the translation" width={300} onClose={onClose}>
      <MenuRow
        label={shown ? "Show original" : "Show the translation"}
        detail="This message"
        onPress={() => {
          onClose();
          onPress();
        }}
      />
      <MenuRow
        label="Translate into"
        detail={ownName(into)}
        right={<Next size={16} color={t.ink} />}
        onPress={() => setSelects(true)}
      />
      {canStop && (
        <>
          <MenuLine />
          <MenuRow
            label={`Never translate ${from}`}
            detail="You read it"
            onPress={() => {
              onClose();
              if (shown) onPress();
              void run(() =>
                changeHere(`Tutti never translates ${from}`, (s) => ({
                  languages: [...readLanguages(s), from],
                  language: "",
                })),
              );
            }}
          />
        </>
      )}
    </Popover>
  );
}

/** What Tutti does after a failure on this network, in the menu of a failed message. */
export function FailOptions(props: { network: string; label: string; run: Run; onDone: () => void }) {
  const { network, label, run, onDone } = props;
  const s = useContext(PrefsContext);
  const menu = useAnchor();
  const tries = s.networkRules[network]?.sendTries ?? s.sendTries;
  const change = (rule: Partial<NetworkRules>) =>
    changeHere(`The choice for ${label} is changed`, (now) => withRule(now, network, rule));
  return (
    <>
      <MenuOpener icon={Refresh} title={`If sending by ${label} fails`} menu={menu} />
      {menu.anchor && (
        <Popover anchor={menu.anchor} label={`If sending by ${label} fails`} width={300} onClose={menu.close}>
          <MenuTitle text={`If sending by ${label} fails`} />
          {failOptions(tries).map((o) => (
            <MenuRow
              key={o.value}
              label={o.label}
              selected={o.value === tries}
              onPress={() => {
                onDone();
                void run(() => change({ sendTries: o.value }));
              }}
            />
          ))}
        </Popover>
      )}
    </>
  );
}

const usualNetworks: Record<ReplyBy, string> = {
  [ReplyBy.UNSPECIFIED]: "the network of the last message",
  [ReplyBy.MOST_USED]: "the network that you use most",
  [ReplyBy.ASK]: "Tutti asks each time",
};

/** The last row of the menu of the networks: each new message to this person goes by the selected one. */
export function FixedNetwork(props: {
  chat: Chat;
  network: string;
  /** The name of the network. */
  label: string;
  /** The first name of the person. */
  to: string;
  run: Run;
  onDone: () => void;
}) {
  const { chat, network, label, to } = props;
  const { replyBy, replyByLastUsed } = useContext(PrefsContext);
  const usual = replyByLastUsed && !replyBy ? "the network that you used last" : usualNetworks[replyBy];
  const own = chat.options?.replyBy ?? "";
  return (
    <MenuSwitch
      label={`Always use ${label} for ${to}`}
      detail={own ? undefined : `Now: ${usual}`}
      on={own === network}
      onChange={(on) => {
        props.onDone();
        const text = on ? `${label} is now fixed for ${to}` : `The network for ${to} is no longer fixed`;
        void props.run(() => changeChatHere(text, chat, { replyBy: on ? network : "" }));
      }}
    />
  );
}
