import { parsePhoneNumberFromString } from "libphonenumber-js/min";

/** A phone number with its spaces, for example "+33 6 55 50 41 18". Each other text stays as it is. */
export const spaced = (text: string) =>
  /^\+\d{7,15}$/.test(text) ? (parsePhoneNumberFromString(text)?.formatInternational() ?? text) : text;
