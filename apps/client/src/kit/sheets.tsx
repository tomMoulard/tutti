import { type ReactNode, useEffect, useState } from "react";
import { Modal, ScrollView, useWindowDimensions, View } from "react-native";
import { Back, Close, type Icon } from "../icons";
import { corners, sizes, spaces, useTheme } from "../theme";
import { Header } from "./bars";
import { IconButton } from "./buttons";
import { type Anchor, Popover } from "./menus";
import { Net } from "./networks";
import { Backdrop, Tap } from "./press";
import { T } from "./text";

/**
 * The buttons at the end of a sheet, with the main one last. On a phone they are
 * below each other, and the main one is the first.
 */
export function SheetButtons(props: {
  /** More space above them, after a field with a note. */
  apart?: boolean;
  children: ReactNode;
}) {
  const phone = useWindowDimensions().width < 600;
  return (
    <View
      style={{
        flexDirection: phone ? "column-reverse" : "row",
        justifyContent: "flex-end",
        gap: spaces.gap,
        marginTop: props.apart ? 8 : 0,
      }}
    >
      {props.children}
    </View>
  );
}

/** The surface of a sheet: in the middle of a large screen, and at the end of a phone. */
function SheetFrame(props: {
  title: string;
  onClose: () => void;
  /** The largest width on a large screen. */
  width: number;
  corner: number;
  children: ReactNode;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const [top, bottom] = phone ? [corners.sheet, 0] : [props.corner, props.corner];
  return (
    // The animation of Modal ends late, and the dialog then takes the Escape
    // key from a menu that opened above it. So the styles of theme.ts move it.
    <Modal transparent animationType="none" onRequestClose={props.onClose}>
      <View
        {...{ dataSet: { sheet: phone ? "slide" : "fade" } }}
        style={{
          flex: 1,
          alignItems: "center",
          justifyContent: phone ? "flex-end" : "center",
          padding: phone ? 0 : 24,
        }}
      >
        <Backdrop dark onPress={props.onClose} />
        <View
          role="dialog"
          aria-label={props.title}
          style={{
            backgroundColor: t.surface,
            borderTopLeftRadius: top,
            borderTopRightRadius: top,
            borderBottomLeftRadius: bottom,
            borderBottomRightRadius: bottom,
            width: "100%",
            maxWidth: props.width,
            maxHeight: "92%",
          }}
        >
          {props.children}
        </View>
      </View>
    </Modal>
  );
}

/** Gives the focus back at the end, when nothing else took it. Modal loses it, because it takes the focus before it looks where it was. */
export function useFocusBack() {
  const [before] = useState(() => globalThis.document?.activeElement as HTMLElement | null);
  useEffect(
    () => () => {
      if (document.activeElement === document.body) before?.focus({ preventScroll: true });
    },
    [before],
  );
}

/** What the user can do with one thing, without a title. A press beside it closes it. */
export function ActionSheet(props: {
  /** Read by a screen reader. */
  title: string;
  actions: { title: string; icon: Icon; run: () => void }[];
  onClose: () => void;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  useFocusBack();
  return (
    <SheetFrame title={props.title} width={phone ? 600 : 300} corner={corners.menu} onClose={props.onClose}>
      <View style={{ padding: 8, ...(phone && { paddingTop: 14, paddingBottom: 34 }) }}>
        {props.actions.map(({ title, icon: Mark, run }) => (
          <Tap
            key={title}
            label={title}
            corner="control"
            onPress={() => {
              props.onClose();
              run();
            }}
            style={{
              minHeight: phone ? 56 : 48,
              flexDirection: "row",
              alignItems: "center",
              gap: spaces.near,
              paddingHorizontal: spaces.side,
            }}
          >
            <Mark color={t.ink} />
            <T weight="medium">{title}</T>
          </Tap>
        ))}
      </View>
    </SheetFrame>
  );
}

/** The spaces around the title of a sheet. A text below the title has its own space above it. */
const titles = {
  dialog: { top: 12, start: 20, end: 12, bottom: 6, text: 0 },
  phone: { top: 4, start: 20, end: 8, bottom: 6, text: 0 },
  // The sheets of a phone without a grabber and a cross.
  question: { top: 22, start: 20, end: 20, bottom: 12, text: 6 },
  list: { top: 18, start: 22, end: 22, bottom: 4, text: 6 },
  // The card beside a thing, at the bottom of a phone.
  card: { top: 8, start: 18, end: 8, bottom: 0, text: 0 },
};

/** The size of the cross in a card. */
const cardCross = 16;

/** The space below the title of a sheet that is a page of its own. */
const belowPageTitle = { dialog: 8, phone: 2 };

/** The spaces at the end of a sheet: below its last part, and around its footer. */
const ends = {
  dialog: {
    none: { last: 20, top: 0, bottom: 0 },
    lined: { last: 20, top: 16, bottom: 16 },
    open: { last: 14, top: 4, bottom: 20 },
  },
  // The sheet of a phone ends above the bar of the system.
  phone: {
    none: { last: 34, top: 0, bottom: 0 },
    lined: { last: 12, top: 8, bottom: 34 },
    open: { last: 12, top: 4, bottom: 34 },
  },
};

/** The line around the first part of a sheet needs this space. */
const lineRoom = 4;

/** A dialog on a large screen, and a sheet from the bottom on a phone. */
export function Sheet(props: {
  title: string;
  /** Shows the icon of a network before the title. */
  network?: string;
  /** What the title means, near it. */
  text?: string;
  /** In gray after the title, for example "1 of 2". */
  step?: string;
  /** It is a page of its own, for example all the options of a chat. */
  page?: boolean;
  /** A phone shows no grabber and no cross. */
  bare?: "question" | "list";
  /** What a phone shows in place of the card beside a thing: it has a small title, and no grabber. */
  card?: boolean;
  /** Returns to what the sheet showed before. */
  onBack?: () => void;
  /** A button before the cross. */
  beside?: ReactNode;
  onClose: () => void;
  children: ReactNode;
  /** Comes after the children. A phone shows only its start, until the user scrolls. */
  more?: ReactNode;
  /** Stays below the part that scrolls. */
  footer?: ReactNode;
  /** Without a line above the footer. */
  openFooter?: boolean;
  /** Less space below the footer, on a phone. */
  tight?: boolean;
  /** The space between the children. */
  gap?: number;
  /** The largest width on a large screen. */
  width?: number;
  /** More space between its parts on a large screen. */
  roomy?: boolean;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const roomy = props.roomy && !phone;
  const { text, more, footer, openFooter, gap = roomy ? 18 : 16 } = props;
  const bare = phone ? props.bare : undefined;
  const device = phone ? "phone" : "dialog";
  const card = phone && props.card;
  const title = titles[card ? "card" : (bare ?? device)];
  const below = text ? title.text : props.page ? belowPageTitle[device] : title.bottom;
  const end = ends[device][!footer ? "none" : openFooter ? "open" : "lined"];
  const side = card ? 8 : phone ? 16 : 20;
  const [height, setHeight] = useState<number>();
  const shown = more && phone && height !== undefined ? lineRoom + height + end.last : undefined;
  return (
    <SheetFrame
      title={props.title}
      width={props.width ?? 480}
      corner={props.bare === "question" ? corners.dialog : corners.sheet}
      onClose={props.onClose}
    >
      {phone && !bare && !card && (
        <View
          style={{
            alignSelf: "center",
            width: 36,
            height: 4,
            marginTop: 8,
            borderRadius: 2,
            backgroundColor: t.edge,
          }}
        />
      )}
      <View
        style={{
          flexDirection: "row",
          alignItems: "center",
          justifyContent: "space-between",
          paddingLeft: !props.onBack ? title.start : props.step ? 6 : 8,
          paddingRight: title.end,
          paddingTop: title.top,
          paddingBottom: below + (roomy && !text ? 2 : 0),
        }}
      >
        {props.onBack && <IconButton label="Back" icon={Back} onPress={props.onBack} />}
        <View style={{ flex: 1, minWidth: 0, flexDirection: "row", alignItems: "center", gap: spaces.gap }}>
          {props.network && <Net network={props.network} />}
          <T
            bold
            size={card ? sizes.text.normal : sizes.text.header}
            heading
            lines={1}
            style={{ flexShrink: 1 }}
          >
            {props.title}
          </T>
          {props.step && (
            <T size={14} muted>
              {props.step}
            </T>
          )}
        </View>
        {props.beside}
        {!bare && (
          <IconButton
            label="Close"
            icon={Close}
            mark={card ? cardCross : undefined}
            onPress={props.onClose}
          />
        )}
      </View>
      {text && <T style={{ paddingHorizontal: 20, paddingBottom: 12 }}>{text}</T>}
      <ScrollView
        style={{ maxHeight: shown }}
        contentContainerStyle={{
          paddingTop: card ? 0 : lineRoom,
          paddingHorizontal: side,
          paddingBottom: end.last,
          gap,
        }}
      >
        <View style={{ gap }} onLayout={(e) => setHeight(e.nativeEvent.layout.height)}>
          {props.children}
        </View>
        {more}
      </ScrollView>
      {footer && (
        <View
          style={{
            paddingTop: end.top,
            paddingHorizontal: side,
            paddingBottom: phone && props.tight ? 30 : end.bottom,
            borderTopWidth: openFooter ? 0 : 1,
            borderColor: t.line,
          }}
        >
          {footer}
        </View>
      )}
    </SheetFrame>
  );
}

/** A dialog near the top of the screen, without a title bar. The Escape key and a press beside it close it. */
export function TopDialog(props: { title: string; onClose: () => void; children: ReactNode }) {
  const t = useTheme();
  return (
    <Modal transparent animationType="none" onRequestClose={props.onClose}>
      <View style={{ flex: 1, alignItems: "center", paddingHorizontal: 16, paddingTop: 110 }}>
        <Backdrop dark onPress={props.onClose} />
        <View
          role="dialog"
          aria-label={props.title}
          style={{
            width: "100%",
            maxWidth: 640,
            maxHeight: "72%",
            borderRadius: corners.dialog,
            overflow: "hidden",
            backgroundColor: t.surface,
          }}
        >
          {props.children}
        </View>
      </View>
    </Modal>
  );
}

/** A dialog at the right edge of a wide screen, from the top to the bottom. The page beside it stays clear. */
export function SidePane(props: {
  title: string;
  width: number;
  /** Less space around the fields of a form. */
  tight?: boolean;
  onClose: () => void;
  children: ReactNode;
  /** Stays below the part that scrolls. */
  footer: ReactNode;
}) {
  const t = useTheme();
  return (
    <Modal transparent animationType="none" onRequestClose={props.onClose}>
      <Backdrop onPress={props.onClose} />
      <View
        role="dialog"
        aria-label={props.title}
        style={{
          position: "absolute",
          top: 0,
          right: 0,
          bottom: 0,
          width: props.width,
          borderLeftWidth: 1,
          borderColor: t.line,
          backgroundColor: t.surface,
        }}
      >
        <Header title={props.title}>
          <IconButton label="Close" icon={Close} onPress={props.onClose} />
        </Header>
        <ScrollView
          style={{ flex: 1 }}
          contentContainerStyle={{
            paddingVertical: props.tight ? 20 : 24,
            paddingHorizontal: spaces.page,
            gap: props.tight ? 16 : 18,
          }}
        >
          {props.children}
        </ScrollView>
        <View
          style={{
            paddingTop: props.tight ? 10 : 12,
            paddingRight: spaces.page,
            paddingBottom: props.tight ? 16 : 20,
            paddingLeft: props.tight ? spaces.page : 20,
            borderTopWidth: 1,
            borderColor: t.line,
          }}
        >
          {props.footer}
        </View>
      </View>
    </Modal>
  );
}

/** One thing on the complete screen, such as a photo. */
export function FullScreen(props: { title: string; onClose: () => void; children: ReactNode }) {
  const t = useTheme();
  return (
    <Modal transparent animationType="none" onRequestClose={props.onClose}>
      <View
        {...{ dataSet: { sheet: "fade" } }}
        role="dialog"
        aria-label={props.title}
        style={{ flex: 1, backgroundColor: t.panel }}
      >
        {props.children}
      </View>
    </Modal>
  );
}

/** A card beside the thing that it explains, and a sheet from the bottom on a phone. */
export function InfoCard(props: {
  anchor: Anchor;
  title: string;
  width: number;
  height?: number;
  radius?: number;
  /** It ends where the thing ends. */
  end?: boolean;
  onBack?: () => void;
  onClose: () => void;
  children: ReactNode;
}) {
  const { title, onBack, onClose, children } = props;
  const phone = useWindowDimensions().width < 600;
  if (phone)
    return (
      <Sheet card title={title} onBack={onBack} onClose={onClose}>
        <View>{children}</View>
      </Sheet>
    );
  return (
    <Popover
      dialog
      anchor={props.anchor}
      label={title}
      width={props.width}
      height={props.height}
      radius={props.radius}
      end={props.end}
      onClose={onClose}
    >
      <View style={{ flexDirection: "row", alignItems: "center", paddingLeft: onBack ? 0 : 10 }}>
        {onBack && <IconButton label="Back" icon={Back} onPress={onBack} />}
        <T bold heading style={{ flex: 1 }}>
          {title}
        </T>
        <IconButton label="Close" icon={Close} mark={cardCross} onPress={onClose} />
      </View>
      {children}
    </Popover>
  );
}
