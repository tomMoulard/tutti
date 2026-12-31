// Takes the place of the script of Bergamot in a test. A pack holds the name of
// its pair, for example "fr-en", and the translation of "Bonjour" is
// "[fr-en] Bonjour". Each object has the same methods as the real one.

// biome-ignore lint/correctness/noUnusedVariables: The worker of the page calls it.
function loadBergamot({ onRuntimeInitialized }) {
  class Held {
    delete() {}
  }
  class List extends Held {
    items = [];
    push_back(item) {
      this.items.push(item);
    }
  }
  class AlignedMemory extends Held {
    constructor(size) {
      super();
      this.bytes = new Uint8Array(size);
    }
    getByteArrayView() {
      return this.bytes;
    }
  }
  class TranslationModel extends Held {
    constructor(from, into, _config, model, shortlist, words) {
      super();
      const texts = [model, shortlist, ...words.items].map((m) => new TextDecoder().decode(m.bytes).trim());
      this.pair = `${from}-${into}`;
      if (texts.some((text) => text !== this.pair)) throw new Error("a damaged pack");
    }
    translate(text) {
      // The real one also adds a space to a link.
      return `[${this.pair}] ${text.replace(/\?(?=\S)/g, "? ")}`;
    }
  }
  const results = (texts, ...models) => {
    const translated = models.reduce((text, model) => model.translate(text), texts.items[0]);
    return { get: () => ({ getTranslatedText: () => translated }), delete() {} };
  };
  class BlockingService {
    translate = (model, texts) => results(texts, model);
    translateViaPivoting = (first, second, texts) => results(texts, first, second);
  }
  queueMicrotask(onRuntimeInitialized);
  return {
    AlignedMemory,
    AlignedMemoryList: List,
    VectorString: List,
    VectorResponseOptions: List,
    BlockingService,
    TranslationModel,
  };
}
