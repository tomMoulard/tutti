import type { ReactNode } from "react";
import { Modal, ScrollView, useWindowDimensions, View } from "react-native";
import { Close } from "../icons";
import { corners, spaces, useTheme } from "../theme";
import { Header } from "./bars";
import { IconButton } from "./buttons";
import { Backdrop } from "./press";
import { T } from "./text";

/**
 * The buttons at the end of a sheet, with the main one last. On a phone they are
 * below each other, and the main one is the first.
 */
export function SheetButtons(props: { children: ReactNode }) {
  const phone = useWindowDimensions().width < 600;
  return (
    <View
      style={{
        flexDirection: phone ? "column-reverse" : "row",
        justifyContent: "flex-end",
        gap: spaces.gap,
      }}
    >
      {props.children}
    </View>
  );
}

/**
 * A sheet of a phone without a grabber and a cross: a question with its own way out, or a short
 * list. `start` is where its title starts, and `gap` the space below it.
 */
const bareLooks = {
  question: { top: 22, start: 20, gap: 12 },
  list: { top: 18, start: 22, gap: 4 },
};

/** A dialog on a large screen, and a sheet from the bottom on a phone. */
export function Sheet(props: {
  title: string;
  /** What the title means, near it. */
  text?: string;
  /** A phone shows no grabber and no cross. */
  bare?: keyof typeof bareLooks;
  /** A quiet button beside the cross. */
  beside?: ReactNode;
  onClose: () => void;
  children: ReactNode;
  /** Stays below the part that scrolls. */
  footer?: ReactNode;
  /** Without a line above the footer. */
  openFooter?: boolean;
  /** The largest width on a large screen. */
  width?: number;
}) {
  const t = useTheme();
  const phone = useWindowDimensions().width < 600;
  const bare = phone && props.bare && bareLooks[props.bare];
  const { text, footer, openFooter } = props;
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
            borderTopLeftRadius: phone ? 22 : corners.sheet,
            borderTopRightRadius: phone ? 22 : corners.sheet,
            borderBottomLeftRadius: phone ? 0 : corners.sheet,
            borderBottomRightRadius: phone ? 0 : corners.sheet,
            width: "100%",
            maxWidth: props.width ?? 480,
            maxHeight: "92%",
          }}
        >
          {phone && !bare && (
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
              paddingLeft: bare ? bare.start : 20,
              paddingRight: bare ? bare.start : phone ? 8 : 12,
              paddingTop: bare ? bare.top : phone ? 4 : 12,
              paddingBottom: text ? 0 : bare ? bare.gap : phone ? 2 : 8,
            }}
          >
            <T bold size={17} heading lines={1} style={{ flex: 1 }}>
              {props.title}
            </T>
            {props.beside}
            {!bare && <IconButton label="Close" icon={Close} onPress={props.onClose} />}
          </View>
          {text && (
            <T
              style={{ paddingHorizontal: 20, paddingTop: bare ? 6 : 0, paddingBottom: bare ? bare.gap : 12 }}
            >
              {text}
            </T>
          )}
          <ScrollView
            contentContainerStyle={{
              // The line around the first part needs these 4.
              paddingTop: 4,
              paddingHorizontal: phone ? 16 : 20,
              // Without a footer, the sheet of a phone ends above the bar of the system.
              paddingBottom: openFooter && !phone ? 14 : !phone ? 20 : footer ? 12 : 34,
              gap: phone ? 16 : 18,
            }}
          >
            {props.children}
          </ScrollView>
          {footer && (
            <View
              style={{
                paddingTop: openFooter ? 4 : phone ? 8 : 16,
                paddingHorizontal: phone ? 16 : 20,
                paddingBottom: phone ? 34 : openFooter ? 20 : 16,
                borderTopWidth: openFooter ? 0 : 1,
                borderColor: t.line,
              }}
            >
              {footer}
            </View>
          )}
        </View>
      </View>
    </Modal>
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
            borderRadius: corners.sheet,
            overflow: "hidden",
            backgroundColor: t.surface,
            boxShadow: `0 24px 64px ${t.shadow}`,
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
            paddingTop: 12,
            paddingRight: spaces.page,
            paddingBottom: 20,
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
