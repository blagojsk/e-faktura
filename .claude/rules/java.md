# Java

## Build

- The library compiles with `--release` at the repository's Java (`maven.compiler.release` in `java/pom.xml`).
- Point `JAVA_HOME` at that Java for Maven (on macOS, `JAVA_HOME=$(/usr/libexec/java_home -v 25)`); `java` on PATH may
  be older. Read Maven's own exit code. Never two Maven builds in one tree.
- `spotless:check` (google-java-format) runs at `validate`, in the same build as the tests, so the tree it passes is
  the tree tested.
- The `release` profile signs with GPG and publishes to Maven Central; only the release workflow activates it.

## Style

- No Lombok: records, plain Java, `final` parameters.
- No empty line between a statement and a closing bracket, or between two closing brackets. One name per concept.
- Prefer `forEach` or streams to `for`. Private methods at the bottom.

## Tests

- 90% line and 80% branch coverage (JaCoCo), the PKCS#11 pathway excluded because it needs a hardware token. Floors
  only go up; unreachable code is deleted, not excluded.
- Assert the wire, never a round trip. No live provider: the recording gateway or WireMock.

## Dependencies

- No runtime dependency. Test dependencies only (JUnit, AssertJ, WireMock).
