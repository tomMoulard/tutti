package app.tutti;

import java.io.ByteArrayOutputStream;
import java.math.BigInteger;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.KeyFactory;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.security.SecureRandom;
import java.security.interfaces.ECPrivateKey;
import java.security.interfaces.ECPublicKey;
import java.security.spec.ECGenParameterSpec;
import java.security.spec.ECPoint;
import java.security.spec.ECPublicKeySpec;
import java.security.spec.PKCS8EncodedKeySpec;
import java.util.Arrays;
import javax.crypto.Cipher;
import javax.crypto.KeyAgreement;
import javax.crypto.Mac;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;

/**
 * Reads the notifications that the hub encrypted for this phone, as a browser does (RFC 8291). Google
 * carries them and cannot read them. This class uses nothing of Android, so internal/webpush tests it.
 *
 * @param own the private key, which never leaves the phone
 * @param open the public key, as a point of 65 bytes
 * @param auth a secret of 16 bytes that the hub also has
 */
record Secret(byte[] own, byte[] open, byte[] auth) {
  static Secret create() throws GeneralSecurityException {
    KeyPairGenerator g = KeyPairGenerator.getInstance("EC");
    g.initialize(new ECGenParameterSpec("secp256r1"));
    KeyPair pair = g.generateKeyPair();
    ECPoint p = ((ECPublicKey) pair.getPublic()).getW();
    byte[] open = new byte[65];
    open[0] = 4;
    put(p.getAffineX(), open, 33);
    put(p.getAffineY(), open, 65);
    byte[] auth = new byte[16];
    new SecureRandom().nextBytes(auth);
    return new Secret(pair.getPrivate().getEncoded(), open, auth);
  }

  /** Writes a number in 32 bytes that stop before end. A BigInteger can have fewer bytes, or a zero more. */
  private static void put(BigInteger n, byte[] to, int end) {
    byte[] b = n.toByteArray();
    int size = Math.min(b.length, 32);
    System.arraycopy(b, b.length - size, to, end - size, size);
  }

  /** The body is a salt (16), the size of a part (4), the length of a key (1), a key (65), and the text. */
  String read(byte[] body) throws GeneralSecurityException {
    if (body.length < 86 + 17 || body[20] != 65) throw new GeneralSecurityException("This is not a notification");
    byte[] salt = Arrays.copyOf(body, 16);
    byte[] sender = Arrays.copyOfRange(body, 21, 86);
    KeyFactory ec = KeyFactory.getInstance("EC");
    ECPrivateKey key = (ECPrivateKey) ec.generatePrivate(new PKCS8EncodedKeySpec(own));
    ECPoint point =
        new ECPoint(
            new BigInteger(1, Arrays.copyOfRange(sender, 1, 33)), new BigInteger(1, Arrays.copyOfRange(sender, 33, 65)));
    KeyAgreement both = KeyAgreement.getInstance("ECDH");
    both.init(key);
    both.doPhase(ec.generatePublic(new ECPublicKeySpec(point, key.getParams())), true);
    byte[] secret = derive(both.generateSecret(), auth, join(text("WebPush: info\0"), open, sender), 32);
    Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
    c.init(
        Cipher.DECRYPT_MODE,
        new SecretKeySpec(derive(secret, salt, text("Content-Encoding: aes128gcm\0"), 16), "AES"),
        new GCMParameterSpec(128, derive(secret, salt, text("Content-Encoding: nonce\0"), 12)));
    byte[] out = c.doFinal(body, 86, body.length - 86);
    int end = out.length - 1; // A 2 ends the text, and zeros can follow it.
    while (end > 0 && out[end] == 0) end--;
    return new String(out, 0, end, StandardCharsets.UTF_8);
  }

  /** HKDF with SHA-256, for one block at most. */
  private static byte[] derive(byte[] secret, byte[] salt, byte[] info, int size) throws GeneralSecurityException {
    return Arrays.copyOf(hash(hash(salt, secret), join(info, new byte[] {1})), size);
  }

  private static byte[] hash(byte[] key, byte[] text) throws GeneralSecurityException {
    Mac m = Mac.getInstance("HmacSHA256");
    m.init(new SecretKeySpec(key, "HmacSHA256"));
    return m.doFinal(text);
  }

  private static byte[] text(String s) {
    return s.getBytes(StandardCharsets.US_ASCII);
  }

  private static byte[] join(byte[]... parts) {
    ByteArrayOutputStream all = new ByteArrayOutputStream();
    for (byte[] p : parts) all.write(p, 0, p.length);
    return all.toByteArray();
  }
}
