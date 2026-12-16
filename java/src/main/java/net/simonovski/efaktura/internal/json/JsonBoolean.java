package net.simonovski.efaktura.internal.json;

public record JsonBoolean(boolean value) implements JsonValue {

  public static final JsonBoolean TRUE = new JsonBoolean(true);
  public static final JsonBoolean FALSE = new JsonBoolean(false);

  public static JsonBoolean of(final boolean value) {
    return value ? TRUE : FALSE;
  }
}
