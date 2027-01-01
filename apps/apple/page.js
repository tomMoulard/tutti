// Runs before the page. WebKit in an app has no notifications and no badge, so
// this gives them to the page in the form of a browser. Page.swift adds the
// first line, which sets tuttiPermission.
(() => {
  const send = (kind, data = {}) => webkit.messageHandlers.tutti.postMessage({ kind, ...data });
  // Only the notifications without a button, for their onclick.
  const shown = new Map();
  let number = 0;
  // The system keeps a notification longer than the page lives. So its name is its
  // tag (one notification for each chat, as in a browser), and the system
  // keeps the target and gives it back with the click. A reload of the page then
  // loses nothing, and a new notification replaces only the one of its chat.
  const nameOf = (options) => options.tag || `n${Date.now()}-${++number}`;
  const targetOf = (options) => (typeof options.data === "string" ? options.data : (options.data?.target ?? ""));
  const show = (id, title, options, actions) =>
    send("notify", {
      id,
      title,
      body: options.body ?? "",
      silent: Boolean(options.silent),
      target: targetOf(options),
      actions,
    });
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
      this.id = nameOf(options);
      shown.set(this.id, this);
      show(this.id, title, options, []);
    }
    close() {
      // A newer notification of the same chat has the same name, and it stays.
      if (shown.get(this.id) !== this) return;
      shown.delete(this.id);
      send("close", { id: this.id });
    }
  }
  window.Notification = AppNotification;

  // The page asks the service worker for a notification with buttons.
  if (window.ServiceWorkerRegistration)
    ServiceWorkerRegistration.prototype.showNotification = async (title, options = {}) => {
      const id = nameOf(options);
      shown.delete(id);
      const actions = (options.actions ?? []).map((a) => ({ id: a.action, title: a.title }));
      show(id, title, options, actions);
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

  let mayRead = () => undefined;
  window.tuttiMayReadContacts = () =>
    new Promise((done) => {
      mayRead = done;
      send("mayContacts");
    });
  window.tuttiContactsMay = (yes) => mayRead(yes === "yes");
  let added = () => undefined;
  window.tuttiAddContact = (contact) =>
    new Promise((done) => {
      added = done;
      send("addContact", { contact });
    });
  window.tuttiContactAdded = (answer) => added(JSON.parse(answer));

  // The same answer as tuttiLoggedIn of the Android app.
  // Each login has a number, because a new one closes the window of the old one.
  const logins = new Map();
  window.tuttiOpenLogin = (wish) =>
    new Promise((done) => {
      const id = `l${++number}`;
      logins.set(id, done);
      send("login", { id, wish });
    });
  window.tuttiCloseLogin = () => send("closeLogin");
  window.tuttiLoginEnded = (id, answer) => {
    logins.get(id)?.(JSON.parse(answer));
    logins.delete(id);
  };

  // Only an iPhone stops an open app, so only there Apple brings the notifications.
  if (window.tuttiIsPhone) {
    let answer = () => undefined;
    window.tuttiApplePush = {
      start: () =>
        new Promise((done) => {
          answer = done;
          send("push");
        }),
      stop: () => send("pushStop"),
    };
    window.tuttiPushed = (values) => answer(JSON.parse(values));
    // The app answers now and after each change of the Focus, in tuttiFocus of the page.
    window.tuttiAskFocus = () => send("focus");
  } else {
    // The keys that the Mac app takes from all the apps. It calls tuttiGlobalKey and
    // tuttiKeysRefused of the page.
    window.tuttiGlobalKeys = (keys) => send("globalKeys", { keys });
    window.tuttiGlobalKeys({}); // The page before had a user, and this one possibly has none.
  }

  window.tuttiAllowed = (permission) => {
    tuttiPermission = permission;
    for (const done of waiting.splice(0)) done(permission);
  };
  window.tuttiClicked = (id, button, target = "") => {
    const what = shown.get(id);
    shown.delete(id);
    if (what && !button) what.onclick?.();
    else if (target)
      navigator.serviceWorker?.dispatchEvent(new MessageEvent("message", { data: { target, button } }));
  };
})();
