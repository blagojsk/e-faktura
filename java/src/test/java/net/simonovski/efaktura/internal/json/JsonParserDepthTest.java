package net.simonovski.efaktura.internal.json;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatCode;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

/**
 * Mirrors the Go suite's depth-limit cases: both parsers refuse beyond 10000 levels, never
 * overflow.
 */
class JsonParserDepthTest {

  @ParameterizedTest
  @ValueSource(strings = {"[", "{\"a\":"})
  void aDocumentNestedBeyondTheLimitIsRefusedNotOverflowed(final String open) {
    String over = open.repeat(JsonParser.MAX_DEPTH + 1);

    assertThatThrownBy(() -> JsonParser.parse(over))
        .isInstanceOfSatisfying(JsonException.class, e -> assertThat(e.tooDeep()).isTrue())
        .hasMessage("Nested deeper than 10000 levels");
    assertThatThrownBy(() -> JsonParser.parseStrict(over))
        .isInstanceOfSatisfying(JsonException.class, e -> assertThat(e.tooDeep()).isTrue());
  }

  @Test
  void exactlyAtTheLimitTheNestingIsStillRead() {
    String atLimit = "[".repeat(JsonParser.MAX_DEPTH) + "]".repeat(JsonParser.MAX_DEPTH);

    assertThatCode(() -> JsonParser.parse(atLimit)).doesNotThrowAnyException();
  }

  @Test
  void siblingsDoNotAccumulateDepth() {
    String wide = "[" + "[],".repeat(JsonParser.MAX_DEPTH + 5) + "{}]";

    assertThatCode(() -> JsonParser.parse(wide)).doesNotThrowAnyException();
  }

  @Test
  void aSyntaxErrorIsNotTooDeep() {
    assertThatThrownBy(() -> JsonParser.parse("["))
        .isInstanceOfSatisfying(JsonException.class, e -> assertThat(e.tooDeep()).isFalse());
  }
}
