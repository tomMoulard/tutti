// Runs before the page. WebKit in an app has no notifications and no badge, so
// this gives them to the page in the form of a browser. main.swift adds the
// first line, which sets tuttiPermission.
(() => {
  const send = (kind, data = {}) => webkit.messageHandlers.tutti.postMessage({ kind, ...data });
  const shown = new Map();
  let number = 0;
  const waiting = [];
  const readers = [];

  class AppNotification {
    static get permission() {
      return tuttiPermission;
    }
    static requestPermission() {
      return new Promise((done) => {
        waiting.push(done);
        send("ask");
      });
    }
    constructor(title, options = {}) {
      this.id = `n${++number}`;
      shown.set(this.id, this);
      send("notify", { id: this.id, title, body: options.body ?? "", silent: Boolean(options.silent), actions: [] });
    }
    close() {
      shown.delete(this.id);
      send("close", { id: this.id });
    }
  }
  window.Notification = AppNotification;

  // The page asks the service worker for a notification with buttons.
  if (window.ServiceWorkerRegistration)
    ServiceWorkerRegistration.prototype.showNotification = async (title, options = {}) => {
      const id = `n${++number}`;
      shown.set(id, options.data);
      const actions = (options.actions ?? []).map((a) => ({ id: a.action, title: a.title }));
      send("notify", { id, title, body: options.body ?? "", silent: Boolean(options.silent), actions });
    };

  navigator.setAppBadge = async (count = 0) => send("badge", { count });
  // A passkey needs an app with an Apple certificate.
  Object.defineProperty(window, "PublicKeyCredential", { value: undefined });

  // The same answer as from the Android app, see apps/client/src/shell.ts.
  window.tuttiReadContacts = () =>
    new Promise((done) => {
      readers.push(done);
      send("contacts");
    });
  window.tuttiContactsRead = (book) => {
    for (const done of readers.splice(0)) done(JSON.parse(book));
  };

  window.tuttiAllowed = (permission) => {
    tuttiPermission = permission;
    for (const done of waiting.splice(0)) done(permission);
  };
  window.tuttiClicked = (id, button) => {
    const what = shown.get(id);
    if (what instanceof AppNotification) what.onclick?.();
    else if (what) navigator.serviceWorker.dispatchEvent(new MessageEvent("message", { data: { target: what, button } }));
    shown.delete(id);
  };
})();
