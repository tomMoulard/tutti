import { type ComponentRef, useEffect, useRef, useState } from "react";
import { Image, ScrollView, useWindowDimensions, View, type ViewStyle } from "react-native";
import { errorText } from "./api";
import { aboutFile, getFile } from "./files";
import type { Attachment } from "./gen/tutti/v1/tutti_pb";
import { File as FileIcon } from "./icons";
import { ErrorText, T } from "./kit";
import { closePdf, drawPage, openPdf, type Pdf } from "./pdf";
import { useTheme } from "./theme";
import { whenVisible } from "./translate";

/** A file that Tutti cannot show. */
export function NoPreview(props: { file: Attachment; reason?: string }) {
  const t = useTheme();
  return (
    <View style={{ flex: 1, alignItems: "center", justifyContent: "center", gap: 10, padding: 20 }}>
      <FileIcon size={48} color={t.muted} />
      <T weight="medium">{aboutFile(props.file)}</T>
      <T muted style={{ textAlign: "center" }}>
        {props.reason ?? "Tutti has no preview for this file."} Download it to open it.
      </T>
    </View>
  );
}

// The browser zooms with two fingers. A move to the side goes to the next file.
const upAndDown = { touchAction: "pan-y pinch-zoom" } as ViewStyle;

/** All the pages of a PDF, one below the other. The browser draws them. */
export function PdfPages(props: { file: Attachment }) {
  const { id } = props.file;
  const [pdf, setPdf] = useState<{ doc: Pdf; shape: number }>();
  const [error, setError] = useState("");
  const [width, setWidth] = useState(0);
  const phone = useWindowDimensions().width < 600;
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
  if (error) return <NoPreview file={props.file} reason={error} />;
  return (
    <ScrollView
      onLayout={(e) => setWidth(e.nativeEvent.layout.width)}
      style={[{ flex: 1 }, upAndDown]}
      contentContainerStyle={{ flexGrow: 1, justifyContent: "center", alignItems: "center", gap: 16 }}
    >
      {pdf &&
        width > 0 &&
        Array.from({ length: pdf.doc.numPages }, (_, i) => (
          <PdfPage
            key={i}
            pdf={pdf.doc}
            at={i + 1}
            // The next pages have the shape of the first one until they are ready.
            shape={pdf.shape}
            width={Math.min(width, phone ? width : 900)}
            name={`${props.file.name}, page ${i + 1}`}
          />
        ))}
    </ScrollView>
  );
}

function PdfPage(props: { pdf: Pdf; at: number; shape: number; width: number; name: string }) {
  const t = useTheme();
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
        borderRadius: 8,
        borderWidth: 1,
        borderColor: t.line,
        backgroundColor: "#FFFFFF",
        overflow: "hidden",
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
