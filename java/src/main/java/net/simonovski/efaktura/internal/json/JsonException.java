package net.simonovski.efaktura.internal.json;

/**
 * Malformed JSON text, or a well-formed document that does not have the shape a caller asked for.
 */
public final class JsonException extends RuntimeException {

  private final boolean tooDeep;

  public JsonException(final String message) {
    this(message, false);
  }

  JsonException(final String message, final boolean tooDeep) {
    super(message);
    this.tooDeep = tooDeep;
  }

  /**
   * True when the text nests deeper than {@link JsonParser#MAX_DEPTH}, not when it is malformed.
   */
  public boolean tooDeep() {
    return tooDeep;
  }
}
