import { type ComponentRef, type Ref, useEffect, useRef, useState } from "react";
import { Image, ScrollView, View } from "react-native";
import { errorText } from "./api";
import { aboutFile, getFile } from "./files";
import type { Attachment } from "./gen/tutti/v1/tutti_pb";
import { File as FileIcon } from "./icons";
import { ErrorText, T } from "./kit";
import { closePdf, drawPage, openPdf, type Pdf } from "./pdf";
import { useTheme } from "./theme";
import { whenVisible } from "./translate";
import type { Size } from "./zoom";

/** A file that Tutti cannot show. */
export function NoPreview(props: { file: Attachment; reason?: string }) {
  const t = useTheme();
  return (
    <View
      style={{
        flex: 1,
        alignItems: "center",
        justifyContent: "center",
        gap: 10,
        padding: 20,
        backgroundColor: t.soft, // Also where the place around a file is black.
      }}
    >
      <FileIcon size={48} color={t.muted} />
      <T weight="medium">{aboutFile(props.file)}</T>
      <T muted style={{ textAlign: "center" }}>
        {props.reason ?? "Tutti has no preview for this file."} Download it to open it.
      </T>
    </View>
  );
}

/** The widest page that a person reads from the left to the right. */
const readable = 900;

/** The element with the pages of a PDF, when they are longer than the screen. */
export function longPages(pages: ComponentRef<typeof ScrollView> | null): HTMLElement | undefined {
  const el = pages as unknown as HTMLElement | null;
  return el && el.scrollHeight > el.clientHeight ? el : undefined;
}

/** All the pages of a PDF, one below the other. The browser draws them. */
export function PdfPages(props: {
  ref?: Ref<ComponentRef<typeof ScrollView>>;
  file: Attachment;
  /** The largest width of a page. */
  widest: number;
  /** The space above the first page and below the last one. */
  space: number;
}) {
  const { file, widest, space } = props;
  const { id } = file;
  const [pdf, setPdf] = useState<{ doc: Pdf; shape: number }>();
  const [error, setError] = useState("");
  const [box, setBox] = useState<Size>();
  useEffect(() => {
    let gone = false;
    let doc: Pdf | undefined;
    const open = async () => {
      doc = await openPdf(await getFile(id));
      const first = (await doc.getPage(1)).getViewport({ scale: 1 });
      if (gone) closePdf(doc);
      else setPdf({ doc, shape: first.width / first.height });
    };
    open().catch((e) => {
      if (!gone) setError(errorText(e));
    });
    return () => {
      gone = true;
      if (doc) closePdf(doc);
    };
  }, [id]);
  if (error)
    return (
      <View style={{ flex: 1, width: "100%" }}>
        <NoPreview file={file} reason={error} />
      </View>
    );
  // A plan shows completely. A page of text is as wide as it is easy to read, and scrolls.
  const fits = (shape: number, { width, height }: Size) =>
    shape > 1
      ? Math.min(width, widest, Math.max(height - 2 * space, 0) * shape)
      : Math.min(width, widest, readable);
  return (
    <ScrollView
      ref={props.ref}
      // A press on the bar is a press on the file, so the pages show no bar.
      showsVerticalScrollIndicator={false}
      onLayout={(e) => setBox(e.nativeEvent.layout)}
      style={{ flex: 1, width: "100%" }}
      contentContainerStyle={{
        flexGrow: 1,
        justifyContent: "center",
        alignItems: "center",
        gap: 16,
        paddingVertical: space,
      }}
    >
      {pdf &&
        box &&
        Array.from({ length: pdf.doc.numPages }, (_, i) => (
          <PdfPage
            key={i}
            pdf={pdf.doc}
            at={i + 1}
            // The next pages have the shape of the first one until they are ready.
            shape={pdf.shape}
            width={fits(pdf.shape, box)}
            name={`${file.name}, page ${i + 1}`}
          />
        ))}
    </ScrollView>
  );
}

function PdfPage(props: { pdf: Pdf; at: number; shape: number; width: number; name: string }) {
  const { pdf, at, width } = props;
  const place = useRef<ComponentRef<typeof View>>(null);
  const [page, setPage] = useState<{ url: string; shape: number }>();
  const [error, setError] = useState("");
  useEffect(() => {
    let gone = false;
    let url = "";
    const draw = async () => {
      const dots = width * Math.min(globalThis.devicePixelRatio || 1, 2);
      const { picture, shape } = await drawPage(pdf, at, dots, 6000);
      if (gone) return;
      url = URL.createObjectURL(picture);
      setPage({ url, shape });
    };
    // The work also fails when the viewer closes the file during it, and nobody looks then.
    const failed = (e: unknown) => {
      if (!gone) setError(errorText(e));
    };
    const stop = whenVisible(place.current, () => void draw().catch(failed));
    return () => {
      gone = true;
      stop();
      if (url) URL.revokeObjectURL(url);
    };
  }, [pdf, at, width]);
  return (
    <View
      ref={place}
      style={{
        width,
        aspectRatio: page?.shape ?? props.shape,
        backgroundColor: "#FFFFFF",
      }}
    >
      {!page && <ErrorText text={error} />}
      {page && (
        <Image
          source={{ uri: page.url }}
          resizeMode="contain"
          aria-label={props.name}
          style={{ width: "100%", height: "100%" }}
        />
      )}
    </View>
  );
}
