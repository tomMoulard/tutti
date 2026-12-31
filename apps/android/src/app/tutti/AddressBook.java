package app.tutti;

import android.accounts.Account;
import android.content.ContentProviderOperation;
import android.content.ContentResolver;
import android.content.OperationApplicationException;
import android.database.Cursor;
import android.net.Uri;
import android.os.Build;
import android.os.RemoteException;
import android.provider.BaseColumns;
import android.provider.ContactsContract;
import android.provider.ContactsContract.CommonDataKinds.Email;
import android.provider.ContactsContract.CommonDataKinds.Phone;
import android.provider.ContactsContract.CommonDataKinds.Photo;
import android.provider.ContactsContract.CommonDataKinds.StructuredName;
import android.provider.ContactsContract.Data;
import android.provider.ContactsContract.PhoneLookup;
import android.provider.ContactsContract.RawContacts;
import android.util.Base64;
import java.util.ArrayList;
import java.util.List;
import org.json.JSONArray;
import org.json.JSONObject;

/** Adds the contacts that the user creates in Tutti to the address book of the phone. */
final class AddressBook {
  private AddressBook() {}

  /**
   * Adds a contact with a "firstName", a "lastName", "phones", "emails", and maybe a "photo" in
   * base64. It returns false, and changes nothing, when a contact has one of the addresses. Two
   * requests wait for each other, so the second one finds the contact of the first one.
   */
  static synchronized boolean add(ContentResolver phone, JSONObject contact)
      throws OperationApplicationException, RemoteException {
    List<String> phones = texts(contact.optJSONArray("phones"));
    List<String> emails = texts(contact.optJSONArray("emails"));
    if (hasOne(phone, PhoneLookup.CONTENT_FILTER_URI, phones)) return false;
    if (hasOne(phone, Email.CONTENT_LOOKUP_URI, emails)) return false;

    ArrayList<ContentProviderOperation> rows = new ArrayList<>();
    Account account = account(phone);
    rows.add(
        ContentProviderOperation.newInsert(RawContacts.CONTENT_URI)
            .withValue(RawContacts.ACCOUNT_NAME, account == null ? null : account.name)
            .withValue(RawContacts.ACCOUNT_TYPE, account == null ? null : account.type)
            .build());
    rows.add(
        row(StructuredName.CONTENT_ITEM_TYPE)
            .withValue(StructuredName.GIVEN_NAME, contact.optString("firstName"))
            .withValue(StructuredName.FAMILY_NAME, contact.optString("lastName"))
            .build());
    for (String p : phones) {
      rows.add(
          row(Phone.CONTENT_ITEM_TYPE)
              .withValue(Phone.NUMBER, p)
              .withValue(Phone.TYPE, Phone.TYPE_MOBILE)
              .build());
    }
    for (String e : emails) {
      rows.add(
          row(Email.CONTENT_ITEM_TYPE)
              .withValue(Email.ADDRESS, e)
              .withValue(Email.TYPE, Email.TYPE_OTHER)
              .build());
    }
    String photo = contact.optString("photo");
    if (!photo.isEmpty()) {
      rows.add(
          row(Photo.CONTENT_ITEM_TYPE)
              .withValue(Photo.PHOTO, Base64.decode(photo, Base64.DEFAULT))
              .build());
    }
    phone.applyBatch(ContactsContract.AUTHORITY, rows);
    return true;
  }

  /** A row of the contact that the first operation adds. */
  private static ContentProviderOperation.Builder row(String kind) {
    return ContentProviderOperation.newInsert(Data.CONTENT_URI)
        .withValueBackReference(Data.RAW_CONTACT_ID, 0)
        .withValue(Data.MIMETYPE, kind);
  }

  private static boolean hasOne(ContentResolver phone, Uri search, List<String> addresses) {
    for (String a : addresses) {
      Uri question = Uri.withAppendedPath(search, Uri.encode(a));
      try (Cursor c = phone.query(question, new String[] {BaseColumns._ID}, null, null, null)) {
        if (c != null && c.getCount() > 0) return true;
      }
    }
    return false;
  }

  /**
   * The account that the user selected for new contacts, or null. For null, Android selects it: its
   * own default account from version 16, and the memory of the phone before.
   */
  @SuppressWarnings("deprecation") // Android 16 replaced it, and does the same without a name.
  private static Account account(ContentResolver phone) {
    if (Build.VERSION.SDK_INT < 33 || Build.VERSION.SDK_INT >= 36) return null;
    return ContactsContract.Settings.getDefaultAccount(phone);
  }

  private static List<String> texts(JSONArray all) {
    List<String> out = new ArrayList<>();
    for (int i = 0; all != null && i < all.length(); i++) out.add(all.optString(i));
    return out;
  }
}
