import type { PDFDocumentProxy } from "pdfjs-dist";
import { version } from "pdfjs-dist/package.json";

export type Pdf = PDFDocumentProxy;
type Library = typeof import("pdfjs-dist");

// scripts/copy-pdf.sh puts the files in these two folders of the page.
const code = `/_expo/pdf-${version}`;
const data = `${globalThis.location?.origin}/pdf-${version}`;

let library: Promise<Library> | undefined;

/** Loads the reader of PDF files one time, when the first PDF is on the screen. */
function start(): Promise<Library> {
  library ??= new Promise<Library>((done, fail) => {
    const script = document.createElement("script");
    script.type = "module";
    script.src = `${code}/pdf.min.mjs`;
    script.onload = () => {
      const { pdfjsLib } = globalThis as unknown as { pdfjsLib: Library };
      pdfjsLib.GlobalWorkerOptions.workerSrc = `${code}/pdf.worker.min.mjs`;
      done(pdfjsLib);
    };
    script.onerror = () => {
      script.remove();
      library = undefined; // The next try can work.
      fail(new Error("Tutti cannot load the reader of PDF files."));
    };
    document.head.append(script);
  });
  return library;
}

export async function openPdf(file: Blob): Promise<Pdf> {
  const lib = await start();
  const task = lib.getDocument({
    data: new Uint8Array(await file.arrayBuffer()),
    cMapUrl: `${data}/cmaps/`,
    standardFontDataUrl: `${data}/standard_fonts/`,
    wasmUrl: `${data}/wasm/`,
  });
  try {
    return await task.promise;
  } catch (e) {
    void task.destroy(); // Without this, its worker stays.
    const locked = e instanceof Error && e.name === "PasswordException";
    throw new Error(locked ? "This PDF needs a password." : "Tutti cannot read this PDF.");
  }
}

export const closePdf = (pdf: Pdf) => void pdf.loadingTask.destroy();

/** Draws a page as large as possible in a box of pixels. The shape is its width for a height of 1. */
export async function drawPage(pdf: Pdf, at: number, width: number, height: number) {
  const page = await pdf.getPage(at);
  const full = page.getViewport({ scale: 1 });
  const viewport = page.getViewport({ scale: Math.min(width / full.width, height / full.height) });
  const canvas = newCanvas(viewport.width, viewport.height);
  await page.render({ canvas, viewport }).promise;
  page.cleanup();
  return { picture: await jpeg(canvas), shape: full.width / full.height };
}

/** Draws a photo in the same way, but never larger than it is. */
export async function drawPhoto(file: Blob, size: number): Promise<Blob> {
  const photo = await createImageBitmap(file);
  try {
    return await draw(photo, photo.width, photo.height, size);
  } finally {
    photo.close();
  }
}

/** The time that a video has for its next picture, in milliseconds. */
const patience = 10_000;

/** Draws pictures of a video, from its start to its end, with the same time between them. */
export async function drawVideo(file: Blob, count: number, size: number): Promise<Blob[]> {
  const video = document.createElement("video");
  const next = (event: string) =>
    new Promise<void>((done, fail) => {
      const failed = () => fail(new Error("The browser cannot play this video."));
      video.addEventListener(event, () => done(), { once: true });
      video.onerror = failed;
      setTimeout(failed, patience); // A phone can give no picture and no error.
    });
  const goTo = async (time: number) => {
    video.currentTime = time;
    while (video.seeking) await next("seeked");
  };
  const url = URL.createObjectURL(file);
  try {
    video.muted = true;
    video.playsInline = true;
    video.preload = "auto";
    video.src = `${url}#t=0.001`; // An iPhone shows no picture without a time.
    await next("loadeddata");
    // Some videos do not tell their length. The model then gets the first picture.
    const length = Number.isFinite(video.duration) ? video.duration : 0;
    const pictures: Blob[] = [];
    for (let i = 0; i < (length > 0 ? count : 1); i++) {
      await goTo((length * (i + 0.5)) / count);
      pictures.push(await draw(video, video.videoWidth, video.videoHeight, size));
    }
    return pictures;
  } finally {
    video.removeAttribute("src");
    URL.revokeObjectURL(url);
  }
}

function draw(picture: CanvasImageSource, width: number, height: number, size: number): Promise<Blob> {
  const scale = Math.min(1, size / Math.max(width, height));
  const canvas = newCanvas(width * scale, height * scale);
  const pen = canvas.getContext("2d");
  if (pen) {
    pen.fillStyle = "#FFFFFF"; // A JPEG has no transparent part.
    pen.fillRect(0, 0, canvas.width, canvas.height);
    pen.drawImage(picture, 0, 0, canvas.width, canvas.height);
  }
  return jpeg(canvas);
}

function newCanvas(width: number, height: number): HTMLCanvasElement {
  const canvas = document.createElement("canvas");
  canvas.width = Math.max(1, Math.round(width));
  canvas.height = Math.max(1, Math.round(height));
  return canvas;
}

const jpeg = (canvas: HTMLCanvasElement) =>
  new Promise<Blob>((done, fail) => {
    const take = (b: Blob | null) => (b ? done(b) : fail(new Error("The browser cannot draw this file.")));
    canvas.toBlob(take, "image/jpeg", 0.85);
  });
