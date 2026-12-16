package net.simonovski.efaktura.transport;

import static org.assertj.core.api.Assertions.assertThat;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.Instant;
import java.time.LocalDateTime;
import java.util.Map;
import org.junit.jupiter.api.Test;

/**
 * The prepared requests this suite and the Go one write for each other, in {@code
 * testdata/cross/prepared-<language>-<kind>.json}: the same three requests in both languages, so
 * the JSON each writes is the JSON the other reads, byte for byte. Run with {@code
 * -Dprepared.regenerate=true} to write the Java files again; the Go ones are written by {@code go
 * test ./transport -run PreparedCross -update}.
 */
class PreparedRequestCrossFixturesTest {

  private static final Path CROSS = Path.of("../testdata/cross");
  private static final Instant PREPARED_AT = Instant.parse("2026-01-05T11:00:00.250Z");
  private static final LocalDateTime TIMESTAMP = LocalDateTime.parse("2026-01-05T12:00:00");
  private static final byte[] PAYLOAD =
      "{\"requestTimestamp\":\"2026-01-05T12:00:00\"}".getBytes(StandardCharsets.UTF_8);

  private static Map<String, PreparedRequest<?>> requests() {
    return Map.of(
        "submit",
        new PreparedRequest<>(PreparedRequest.Kind.SUBMIT, PAYLOAD, TIMESTAMP, "100", PREPARED_AT),
        "status",
        new PreparedRequest<>(PreparedRequest.Kind.STATUS, PAYLOAD, TIMESTAMP, null, PREPARED_AT),
        "status-history",
        new PreparedRequest<>(
            PreparedRequest.Kind.STATUS_HISTORY, PAYLOAD, TIMESTAMP, null, PREPARED_AT));
  }

  @Test
  void theJavaFilesAreWhatToJsonWrites() throws IOException {
    for (var entry : requests().entrySet()) {
      Path file = CROSS.resolve("prepared-java-" + entry.getKey() + ".json");
      if (Boolean.getBoolean("prepared.regenerate")) {
        Files.writeString(file, entry.getValue().toJson() + "\n", StandardCharsets.UTF_8);
      }
      assertThat(read(file)).as(file.toString()).isEqualTo(entry.getValue().toJson());
    }
  }

  @Test
  void whatGoWroteIsReadBackAndIsWhatJavaWrites() throws IOException {
    for (var entry : requests().entrySet()) {
      String text = read(CROSS.resolve("prepared-go-" + entry.getKey() + ".json"));

      assertThat(PreparedRequest.fromJson(text)).as(entry.getKey()).isEqualTo(entry.getValue());
      assertThat(text).as(entry.getKey()).isEqualTo(entry.getValue().toJson());
    }
  }

  private static String read(Path file) throws IOException {
    return Files.readString(file, StandardCharsets.UTF_8).stripTrailing();
  }
}
