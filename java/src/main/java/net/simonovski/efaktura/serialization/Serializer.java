package net.simonovski.efaktura.serialization;

import java.time.LocalDateTime;
import net.simonovski.efaktura.model.Document;

/**
 * Turns a {@link Document} into the bytes a gateway expects on the wire.
 *
 * <p>One implementation ships with this library: {@link UjpJsonSerializer}, the shape UJP's type
 * pages and worked examples describe. An entirely different wire format, such as UBL 2.1, would be
 * a new implementation of this interface, which {@code signing} and {@code transport} depend on
 * without knowing the JSON underneath.
 */
public interface Serializer {

  /**
   * Renders {@code document} as wire bytes in this serializer's format.
   *
   * @param requestTimestamp the request's timestamp, Skopje local time; the gateway refuses one
   *     more than five minutes from its own clock, so the transport sources it from the gateway's
   *     server-time service
   */
  byte[] serialize(Document document, LocalDateTime requestTimestamp);

  /**
   * The MIME content type of {@link #serialize}'s output (e.g. for an HTTP {@code Content-Type}).
   */
  String contentType();

  /**
   * Reads back what {@link #serialize} wrote: the facts about the document that a person checks
   * before signing the bytes, taken from the bytes themselves. A signer on another machine uses it
   * to show what it is about to sign without knowing this serializer's wire names.
   *
   * <p>The default refuses, so that a serializer written before this method existed keeps
   * compiling; a serializer whose output is to be shown to a person overrides it.
   *
   * @throws IllegalArgumentException when {@code payload} is not something this serializer writes
   * @throws UnsupportedOperationException when this serializer cannot read its own output back
   */
  default DocumentSummary summarize(final byte[] payload) {
    throw new UnsupportedOperationException(
        getClass().getName() + " cannot read back what it wrote");
  }
}
