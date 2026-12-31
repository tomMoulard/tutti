import { Fragment, type ReactNode } from "react";
import { View } from "react-native";
import { textSelect } from "./device";
import type { Mention } from "./gen/tutti/v1/tutti_pb";
import { T } from "./kit";
import { type Named, ShowNames, takeNames, withNames } from "./mentions";
import { useTheme } from "./theme";

// The networks do not agree on the marks: WhatsApp and Slack write *bold*, and
// others write **bold**. A mark counts only around complete words, so that
// "2*3*4" and "my_file_name" stay as they are.
const inline =
  /(^|[\s(["'])(?:`([^`\n]+)`|(\*\*|__|~~|\*|_|~)(?=[^\s*_~])([^\n]*?[^\s])\3)(?=$|[\s.,!?;:)\]"'])/;

type Look = { color: string; names: Named[]; bold?: boolean; italic?: boolean; struck?: boolean };

function Words(props: Look & { text: string }): ReactNode {
  const t = useTheme();
  const { text, ...look } = props;
  const plain = (s: string) => {
    const shown = <ShowNames text={s} names={look.names} color={look.color} />;
    return look.bold || look.italic || look.struck ? <Styled {...look}>{shown}</Styled> : shown;
  };
  const found = inline.exec(text);
  if (!found) return plain(text);
  const [all, before = "", code, mark = "", body = ""] = found;
  const next = {
    ...look,
    bold: look.bold || mark.startsWith("*") || mark === "__",
    italic: look.italic || mark === "_",
    struck: look.struck || mark.startsWith("~"),
  };
  return (
    <>
      {plain(text.slice(0, found.index) + before)}
      {code !== undefined ? (
        <T color={look.color} size={14} style={{ fontFamily: mono, backgroundColor: `${t.strong}33` }}>
          {withNames(code, look.names)}
        </T>
      ) : (
        <Words {...next} text={body} />
      )}
      <Words {...look} text={text.slice(found.index + all.length)} />
    </>
  );
}

function Styled(props: Look & { children: ReactNode }) {
  return (
    <T
      color={props.color}
      bold={props.bold}
      style={{
        fontStyle: props.italic ? "italic" : "normal",
        textDecorationLine: props.struck ? "line-through" : "none",
      }}
    >
      {props.children}
    </T>
  );
}

export const mono = "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace";
const item = /^\s*(?:([-*•])|(\d{1,3})[.)])\s+(.+)$/;

type Block = { code: string } | { items: { mark: string; text: string }[] } | { text: string };

/** Finds the code, the lists, and the text of a message. */
export function blocksOf(body: string): Block[] {
  const out: Block[] = [];
  body.split(/```[a-z]*\n?([\s\S]+?)\n?```\n?/).forEach((part, i) => {
    if (i % 2 === 1) {
      out.push({ code: part });
      return;
    }
    let text: string[] = [];
    let items: { mark: string; text: string; line: string }[] = [];
    const close = () => {
      // One line with a dash is not a list. It can be a signature.
      if (items.length > 1) out.push({ items });
      else text.push(...items.map((x) => x.line));
      items = [];
    };
    const closeText = () => {
      const all = text.join("\n").replace(/^\n+|\n+$/g, "");
      if (all) out.push({ text: all });
      text = [];
    };
    const lines = part.split("\n");
    lines.forEach((line, n) => {
      const found = item.exec(line);
      if (!found) {
        close();
        text.push(line);
        return;
      }
      if (items.length === 0 && item.test(lines[n + 1] ?? "")) closeText();
      items.push({ mark: found[1] ? "•" : `${found[2]}.`, text: found[3] ?? "", line });
    });
    close();
    closeText();
  });
  return out;
}

/** Marks a login code as bold, where the mark counts. */
const boldCode = (text: string, code: string) =>
  text.replace(new RegExp(`(^|\\s)${code}(?=$|[\\s.,!?;:)\\]"'])`), `$1**${code}**`);

/** The text of a message, with its bold words, its lists, and its code. code is the code of a login. */
export function Markdown(props: { body: string; color: string; mentions: Mention[]; code?: string }) {
  const t = useTheme();
  const { color } = props;
  // The positions of the names are for the text without the new marks.
  const { text, names } = takeNames(props.body, props.mentions);
  const body = props.code ? boldCode(text, props.code) : text;
  const select = { userSelect: textSelect() };
  // Most messages have no marks, and an old message can have a strange layout.
  if (!/[*_~`]|^\s*(?:[-•]|\d+[.)])\s/m.test(body)) {
    return (
      <T color={color} style={select}>
        <ShowNames text={body} names={names} color={color} />
      </T>
    );
  }
  return (
    <View style={{ gap: 6 }}>
      {blocksOf(body).map((b, i) => (
        // The blocks of one text keep their order.
        <Fragment key={i}>
          {"code" in b ? (
            <View style={{ padding: 10, borderRadius: 10, backgroundColor: `${t.strong}33` }}>
              <T color={color} size={13} style={{ ...select, fontFamily: mono }}>
                {withNames(b.code, names)}
              </T>
            </View>
          ) : "items" in b ? (
            <View role="list" style={{ gap: 2 }}>
              {b.items.map((x, n) => (
                <View key={n} role="listitem" style={{ flexDirection: "row", gap: 8 }}>
                  <T color={color}>{x.mark}</T>
                  <T color={color} style={{ ...select, flexShrink: 1 }}>
                    <Words text={x.text} color={color} names={names} />
                  </T>
                </View>
              ))}
            </View>
          ) : (
            <T color={color} style={select}>
              <Words text={b.text} color={color} names={names} />
            </T>
          )}
        </Fragment>
      ))}
    </View>
  );
}
