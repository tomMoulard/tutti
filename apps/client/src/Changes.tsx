import type { Settings } from "./gen/tutti/v1/tutti_pb";
import { Button, Card, ErrorText, ListRow, Sheet, T } from "./kit";
import type { Tab } from "./options";
import type { Change, SetOptions } from "./Settings";

/** One option that differs from its default. */
export type OneChange = {
  tab: Tab;
  /** The name of the option in the API. */
  name: string;
  /** The entry, for an option that has one value for each network, command, or section. */
  entry?: string;
  /** Undefined when a way back needs a question first. The page of the option asks it. */
  back?: (now: Settings) => Change;
};

/** The options whose name in the API is not their name on the page. */
const titles: Record<string, string> = {
  activityDotByAnswer: "Clear the dot",
  activityDotByLine: "Clear the dot",
  activityHidden: "What the activity shows",
  alwaysSpelling: "Correct spelling",
  archiveAfterDays: "Archive quiet chats",
  askFirst: "Ask before a first message",
  askForward: "When you forward, say who wrote it",
  assistantReadsHidden: "The assistant can read hidden chats",
  autoFold: "Fold the chat list by itself",
  autoLockMinutes: "Lock the hidden chats again by itself",
  autoplay: "Play videos and GIFs",
  autoTranslate: "Translate messages",
  background: "Background picture",
  cameraRoll: "Save photos to the camera roll",
  chatOrder: "Order",
  closedSpace: "Outside the hours of a space",
  colors: "Your own colors",
  colorSet: "Colors",
  compactMessages: "Message style",
  css: "Your own CSS",
  enterIsSend: "Send with",
  followThreads: "Follow a thread",
  forwardSilent: "When you forward, say who wrote it",
  fullSenderNames: "Name of the sender",
  groupMinutes: "Group messages sent within",
  hiddenApart: "When unlocked, show the hidden chats",
  hiddenCameraRoll: "The photos of hidden chats go to the camera roll",
  hiddenForward: "Forward from hidden chats",
  hiddenNameOnly: "Notifications of hidden chats",
  hiddenNotInSearch: "Find hidden chats in search",
  hiddenSilent: "Notifications of hidden chats",
  hideDrafts: "Show drafts that are ready",
  hideEverything: "Show “Everything” in the menu",
  hideFoldedChats: "When the chat list is folded",
  hideLinkPreviews: "Show link previews",
  hidePreviews: "Lines of text for each chat",
  initialsOnly: "Contact photo",
  keepDays: "Keep messages",
  keepDeleted: "Keep messages that the author deletes",
  keepOrder: "Keep the order while you look",
  keepPhotoPlace: "Remove the place from photos",
  language: "Language",
  languages: "Languages you read",
  lineWidth: "Longest line of a message",
  listWidth: "Chat list width",
  lockMinutes: "Lock Tutti",
  lockPassphraseOnly: "Open with",
  longPreviews: "Lines of text for each chat",
  mailReply: "Reply to an email with several people",
  mcp: "MCP server",
  messageLines: "Message style",
  networkIconsOneColor: "Network icons",
  networkOnChange: "Network icon",
  networkOrder: "Order of the networks",
  networkRules: "Rules of",
  newEmail: "Email from the main chat",
  noApi: "API",
  noCommandLine: "Command line",
  noContactUpdates: "Update contacts by itself",
  noMotion: "Movement and animation",
  noSpelling: "Correct spelling",
  noVipFirst: "New messages from VIPs at the top",
  noVoiceText: "Voice messages as text",
  openActivity: "Open Tutti on",
  openLastChat: "Open Tutti on",
  photosInChats: "Photos in chats",
  plainText: "Use Markdown",
  quietPinned: "Pinned chats in the sections",
  quotesInChat: "Build threads from quotes",
  readReceipts: "Tell people that you read their message",
  repliesInChat: "Show threads",
  replyByLastUsed: "Reply by",
  sectionOrders: "Order of a section",
  sendTries: "If sending fails",
  shortcuts: "Keys of",
  shortMentions: "Names in a mention",
  showInSwitcher: "Blur Tutti in the app switcher",
  textEmoji: "Turn :) into an emoji",
  textPx: "Text",
  textSize: "Text",
  translateInto: "Translate into",
  translateOnDevice: "Where Tutti translates",
  typingSignal: "Show when you are typing",
  undoSendSeconds: "Undo send",
  voiceTextOnDevice: "Where voice messages become text",
  warnPeople: "Warn before a reply to many people",
};

/** The name of the API says enough for the others, for example "blockScreenshots". */
const wordsOf = (name: string) =>
  name.charAt(0).toUpperCase() + name.slice(1).replace(/[A-Z]/g, (c) => ` ${c.toLowerCase()}`);

/** The options that the user changed, each with its way back. */
export function ChangesSheet(props: {
  changes: OneChange[];
  set: SetOptions;
  error: string;
  /** The name of a page, and of the network or the command of an entry. */
  pageName: (tab: Tab) => string;
  entryName: (id: string) => string;
  onTab: (tab: Tab) => void;
  onClose: () => void;
}) {
  return (
    <Sheet title="Changed by you" onClose={props.onClose}>
      <ErrorText text={props.error} />
      {props.changes.length === 0 ? (
        <T muted>Each option has its first value again.</T>
      ) : (
        <Card>
          {props.changes.map(({ tab, name, entry, back }) => {
            const title = [titles[name] ?? wordsOf(name), entry && props.entryName(entry)]
              .filter(Boolean)
              .join(" ");
            return (
              <ListRow
                key={`${name}/${entry}`}
                title={title}
                subtitle={props.pageName(tab)}
                hint={`Open ${title}`}
                onPress={() => {
                  props.onClose();
                  props.onTab(tab);
                }}
                beside={
                  back && (
                    <Button
                      kind="quiet"
                      label="Reset"
                      hint={`Reset ${title}`}
                      onPress={() => props.set(back)}
                    />
                  )
                }
              />
            );
          })}
        </Card>
      )}
    </Sheet>
  );
}
