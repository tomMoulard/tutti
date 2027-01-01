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
const titles: { [name in keyof Settings]?: string } = {
  activityDotByAnswer: "Clear the dot",
  activityDotByLine: "Clear the dot",
  activityHidden: "What the activity shows",
  alwaysSpelling: "Correct spelling",
  archiveAfterDays: "Archive quiet chats",
  askFirst: "Ask before a first message",
  askForward: "When you forward, say who wrote it",
  askOnDrop: "Drop a file on a chat",
  askSavePlace: "Save files in",
  assistantReadsHidden: "The assistant can read hidden chats",
  autoFold: "Fold the chat list by itself",
  autoLockMinutes: "Lock the hidden chats again by itself",
  autoplay: "Play videos and GIFs",
  autoplayOnWifi: "Play videos and GIFs",
  autoTranslate: "Translate messages",
  background: "Background picture",
  cameraRoll: "Save photos to the camera roll",
  cameraRollAfterDays: "Save photos to the camera roll",
  chatDoubleTap: "Double tap on a chat",
  chatHold: "Press and hold a chat",
  chatLongLeft: "Long swipe left on a chat",
  chatLongRight: "Long swipe right on a chat",
  chatOrder: "Order",
  chatSwipeLeft: "Swipe left on a chat",
  chatSwipeRight: "Swipe right on a chat",
  closedSpace: "Outside the hours of a space",
  codeFont: "Font of code and numbers",
  colors: "Your own colors",
  colorSet: "Colors",
  compactMessages: "Message style",
  composerSwipe: "Swipe the network icon",
  css: "Your own CSS",
  dragMakesTeam: "Drag a chat onto another",
  emailFont: "Font of emails",
  emptySections: "Hide when empty",
  enterIsSend: "Send with",
  phoneEnterSends: "Return key sends",
  foldedNames: "When the chat list is folded",
  followThreads: "Follow a thread",
  font: "Font of Tutti itself",
  forwardSilent: "When you forward, say who wrote it",
  fullSenderNames: "Name of the sender",
  gestureUndoSeconds: "Undo after a gesture",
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
  keepTimed: "Keep messages that delete themselves",
  language: "Language",
  languages: "Languages you read",
  lineWidth: "Longest line of a message",
  listWidth: "Chat list width",
  lockMinutes: "Lock Tutti",
  lockPassphraseOnly: "Open with",
  longPreviews: "Lines of text for each chat",
  longSwipe: "Long swipe starts at",
  mailReply: "Reply to an email with several people",
  mcp: "MCP server",
  messageDoubleTap: "Double tap on a message",
  messageFont: "Font of messages",
  messageHold: "Press and hold a message",
  messageLines: "Message style",
  messageLongLeft: "Long swipe left on a message",
  messageLongRight: "Long swipe right on a message",
  messageSwipe: "Swipe right on a message",
  messageSwipeLeft: "Swipe left on a message",
  messageTwoFingers: "Two fingers up on a message",
  networkIconsOneColor: "Network icons",
  networkOnChange: "Network icon",
  networkOrder: "Order of the networks",
  networkRules: "Rules of",
  newEmail: "Email from the main chat",
  newLineStays: "The line “New” goes away",
  noApi: "API",
  noCommandLine: "Command line",
  noContactUpdates: "Update contacts by itself",
  noDragMerge: "Drag a chat onto another",
  noDropFiles: "Drop a file on a chat",
  noHoldSend: "Hold the send button",
  noHoverActions: "Point at a chat",
  noMergeSuggestions: "Suggest chats of the same person",
  noMotion: "Movement and animation",
  noPageSwipe: "Swipe right on a page",
  noSpelling: "Correct spelling",
  noTrackpadSwipe: "Two-finger swipe on a chat",
  noViewerSwipe: "Swipe left or right on a file",
  noViewerZoom: "Two fingers on a file",
  noVibration: "Vibrate",
  noVipFirst: "New messages from VIPs at the top",
  noVoiceText: "Voice messages as text",
  openActivity: "Open Tutti on",
  openLastChat: "Open Tutti on",
  ownTimeZone: "Time zone",
  photosInChats: "Photos in chats",
  plainText: "Use Markdown",
  pullDown: "Pull down on the list",
  quietPinned: "Pinned chats in the sections",
  quotesInChat: "Build threads from quotes",
  readReceipts: "Tell people that you read their message",
  repliesInChat: "Show threads",
  replyByLastUsed: "Reply by",
  saveFiles: "Save files by itself",
  sectionOrders: "Order of",
  sendTries: "If sending fails",
  shortcuts: "Keys of",
  shortMentions: "Names in a mention",
  showInSwitcher: "Blur Tutti in the app switcher",
  swapSides: "Swap left and right",
  tapSpeed: "Double tap and hold speed",
  textEmoji: "Turn :) into an emoji",
  textPx: "Text",
  textSize: "Text",
  threadsFull: "Open a thread",
  translateInto: "Translate into",
  translateOnDevice: "Where Tutti translates",
  twoFingersUp: "Two fingers up on a chat",
  typingSignal: "Show when you are typing",
  undoSendSeconds: "Undo send",
  viewerDoubleTap: "Double tap a picture",
  viewerDoubleTapVideo: "Double tap a video",
  viewerHold: "Press and hold a file",
  viewerSwipeDown: "Swipe down on a file",
  viewerTap: "Tap once on a file",
  voiceTextOnDevice: "Where voice messages become text",
  warnPeople: "Warn before a reply to many people",
  weekStart: "First day of the week",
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
            const title = [titles[name as keyof Settings] ?? wordsOf(name), entry && props.entryName(entry)]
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
