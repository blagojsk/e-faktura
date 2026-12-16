package net.simonovski.efaktura.internal.json;

import java.math.BigDecimal;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Deque;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * An iterative parser for the RFC 8259 subset this library ever needs to read: response bodies from
 * the UJP gateway. It reads whatever is well-formed; it does not attempt to recover from what is
 * not, or to accept trailing content, comments, or any other non-standard extension.
 */
public final class JsonParser {

  /**
   * How deeply the parser nests before it refuses, the same bound as the Go module's {@code
   * MaxDepth}.
   */
  public static final int MAX_DEPTH = 10_000;

  private final String text;
  private final boolean refuseRepeatedMembers;
  private int pos;
  private int depth;

  private JsonParser(final String text, final boolean refuseRepeatedMembers) {
    this.text = text;
    this.refuseRepeatedMembers = refuseRepeatedMembers;
  }

  /** Parses {@code text}; a member name repeated in one object keeps its last value. */
  public static JsonValue parse(final String text) {
    return parse(text, false);
  }

  /**
   * Parses {@code text} and refuses a member name repeated in one object. For what is shown to a
   * person or checked before it is signed: a reader that keeps the last value could show a
   * different amount than a gateway that keeps the first. The gateway's own answers are read with
   * {@link #parse}, so a quirk there never turns an accepted document into a failure.
   */
  public static JsonValue parseStrict(final String text) {
    return parse(text, true);
  }

  private static JsonValue parse(final String text, final boolean refuseRepeatedMembers) {
    JsonParser parser = new JsonParser(text, refuseRepeatedMembers);
    parser.skipWhitespace();
    JsonValue value = parser.parseValue();
    parser.skipWhitespace();
    if (parser.pos != text.length()) {
      throw new JsonException("Unexpected trailing content at position " + parser.pos);
    }
    return value;
  }

  /**
   * Reads one value with an explicit stack of open containers rather than by recursion, so a deeply
   * nested text meets {@link #MAX_DEPTH}, not a {@link StackOverflowError}.
   */
  private JsonValue parseValue() {
    Deque<Frame> open = new ArrayDeque<>();
    while (true) {
      JsonValue value = null;
      if (pos >= text.length()) {
        throw new JsonException("Unexpected end of input");
      }
      switch (text.charAt(pos)) {
        case '{' -> {
          enter();
          pos++;
          skipWhitespace();
          if (peek() == '}') {
            pos++;
            depth--;
            value = new JsonObject(new LinkedHashMap<>());
          } else {
            Frame frame = new Frame(new LinkedHashMap<>(), null);
            open.push(frame);
            readMemberName(frame);
          }
        }
        case '[' -> {
          enter();
          pos++;
          skipWhitespace();
          if (peek() == ']') {
            pos++;
            depth--;
            value = new JsonArray(new ArrayList<>());
          } else {
            open.push(new Frame(null, new ArrayList<>()));
          }
        }
        case '"' -> value = new JsonString(parseStringLiteral());
        case 't', 'f' -> value = parseBoolean();
        case 'n' -> value = parseNull();
        default -> value = parseNumber();
      }
      while (value != null) {
        if (open.isEmpty()) {
          return value;
        }
        value = attach(open, value);
      }
    }
  }

  private JsonValue attach(final Deque<Frame> open, final JsonValue value) {
    Frame frame = open.peek();
    char closer = frame.members != null ? '}' : ']';
    if (frame.members != null) {
      frame.members.put(frame.key, value);
    } else {
      frame.items.add(value);
    }
    skipWhitespace();
    char c = next();
    if (c == ',') {
      skipWhitespace();
      if (frame.members != null) {
        readMemberName(frame);
      }
      return null;
    }
    if (c == closer) {
      open.pop();
      depth--;
      return frame.members != null ? new JsonObject(frame.members) : new JsonArray(frame.items);
    }
    throw new JsonException("Expected ',' or '" + closer + "' at position " + (pos - 1));
  }

  private void readMemberName(final Frame frame) {
    skipWhitespace();
    String key = parseStringLiteral();
    skipWhitespace();
    expect(':');
    skipWhitespace();
    if (refuseRepeatedMembers && frame.members.containsKey(key)) {
      throw new JsonException("Duplicate member '" + key + "'");
    }
    frame.key = key;
  }

  private void enter() {
    if (++depth > MAX_DEPTH) {
      throw new JsonException("Nested deeper than " + MAX_DEPTH + " levels", true);
    }
  }

  private static final class Frame {
    private final Map<String, JsonValue> members;
    private final List<JsonValue> items;
    private String key;

    private Frame(final Map<String, JsonValue> members, final List<JsonValue> items) {
      this.members = members;
      this.items = items;
    }
  }

  private String parseStringLiteral() {
    expect('"');
    StringBuilder sb = new StringBuilder();
    while (true) {
      if (pos >= text.length()) {
        throw new JsonException("Unterminated string literal");
      }
      char c = text.charAt(pos++);
      if (c == '"') {
        break;
      }
      if (c == '\\') {
        if (pos >= text.length()) {
          throw new JsonException("Unterminated escape sequence");
        }
        char escaped = text.charAt(pos++);
        switch (escaped) {
          case '"' -> sb.append('"');
          case '\\' -> sb.append('\\');
          case '/' -> sb.append('/');
          case 'b' -> sb.append('\b');
          case 'f' -> sb.append('\f');
          case 'n' -> sb.append('\n');
          case 'r' -> sb.append('\r');
          case 't' -> sb.append('\t');
          case 'u' -> {
            if (pos + 4 > text.length()) {
              throw new JsonException("Truncated \\u escape");
            }
            String hex = text.substring(pos, pos + 4);
            pos += 4;
            sb.append((char) Integer.parseInt(hex, 16));
          }
          default -> throw new JsonException("Invalid escape sequence: \\" + escaped);
        }
      } else {
        sb.append(c);
      }
    }
    return sb.toString();
  }

  private JsonValue parseNumber() {
    int start = pos;
    if (peek() == '-') {
      pos++;
    }
    while (pos < text.length() && Character.isDigit(text.charAt(pos))) {
      pos++;
    }
    if (pos < text.length() && text.charAt(pos) == '.') {
      pos++;
      while (pos < text.length() && Character.isDigit(text.charAt(pos))) {
        pos++;
      }
    }
    if (pos < text.length() && (text.charAt(pos) == 'e' || text.charAt(pos) == 'E')) {
      pos++;
      if (pos < text.length() && (text.charAt(pos) == '+' || text.charAt(pos) == '-')) {
        pos++;
      }
      while (pos < text.length() && Character.isDigit(text.charAt(pos))) {
        pos++;
      }
    }
    if (pos == start) {
      throw new JsonException("Expected a value at position " + pos);
    }
    String literal = text.substring(start, pos);
    try {
      return new JsonNumber(new BigDecimal(literal));
    } catch (NumberFormatException e) {
      throw new JsonException("Invalid number literal: " + literal);
    }
  }

  private JsonValue parseBoolean() {
    if (text.startsWith("true", pos)) {
      pos += 4;
      return JsonBoolean.TRUE;
    }
    if (text.startsWith("false", pos)) {
      pos += 5;
      return JsonBoolean.FALSE;
    }
    throw new JsonException("Expected 'true' or 'false' at position " + pos);
  }

  private JsonValue parseNull() {
    if (text.startsWith("null", pos)) {
      pos += 4;
      return JsonNull.INSTANCE;
    }
    throw new JsonException("Expected 'null' at position " + pos);
  }

  private void skipWhitespace() {
    while (pos < text.length() && Character.isWhitespace(text.charAt(pos))) {
      pos++;
    }
  }

  private char peek() {
    if (pos >= text.length()) {
      throw new JsonException("Unexpected end of input");
    }
    return text.charAt(pos);
  }

  private char next() {
    if (pos >= text.length()) {
      throw new JsonException("Unexpected end of input");
    }
    return text.charAt(pos++);
  }

  private void expect(final char expected) {
    char actual = next();
    if (actual != expected) {
      throw new JsonException(
          "Expected '" + expected + "' but found '" + actual + "' at position " + (pos - 1));
    }
  }
}
