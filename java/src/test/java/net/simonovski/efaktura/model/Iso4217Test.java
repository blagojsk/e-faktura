package net.simonovski.efaktura.model;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

import java.io.IOException;
import java.net.URISyntaxException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.Currency;
import java.util.List;
import java.util.Set;
import java.util.stream.Collectors;
import org.junit.jupiter.api.Test;

class Iso4217Test {

  @Test
  void theJdksCurrenciesAreTheListInTestdata() throws Exception {
    Set<String> jdk =
        Currency.getAvailableCurrencies().stream()
            .map(Currency::getCurrencyCode)
            .collect(Collectors.toSet());

    assertThat(jdk).containsExactlyInAnyOrderElementsOf(lines("/iso4217/codes.txt"));
  }

  @Test
  void aPaymentCurrencyIsAcceptedOrRefusedAsTheSharedCasesSay() throws Exception {
    List<String> cases = lines("/iso4217/payment-currencies.txt");

    assertThat(cases).isNotEmpty();
    cases.forEach(
        line -> {
          String[] parts = line.split(" ", 2);
          String code = parts[1];
          if (parts[0].equals("accept")) {
            assertThat(Payment.currency(code).getCurrencyCode()).isEqualTo(code);
            assertThat(
                    new Payment(
                            null, null, null, null, null, null, null, Currency.getInstance(code))
                        .currency()
                        .getCurrencyCode())
                .isEqualTo(code);
          } else {
            assertThat(parts[0]).isEqualTo("refuse");
            assertThatThrownBy(() -> Currency.getInstance(code))
                .describedAs(code)
                .isInstanceOf(IllegalArgumentException.class);
            assertThatThrownBy(() -> Payment.currency(code))
                .describedAs(code)
                .isExactlyInstanceOf(IllegalArgumentException.class)
                .hasMessage(
                    "Not an ISO 4217 currency code: \""
                        + code.replace("\\", "\\\\").replace("\"", "\\\"")
                        + "\"");
          }
        });
  }

  @Test
  void aCodeIsQuotedInTheMessageAsGoQuotesIt() {
    assertThatThrownBy(() -> Payment.currency("a\tb\u0001\u007f\u00e9\u200b"))
        .hasMessage("Not an ISO 4217 currency code: \"a\\tb\\x01\\x7f\u00e9\\u200b\"");
  }

  private static List<String> lines(final String resource) throws IOException, URISyntaxException {
    return Files.readAllLines(Path.of(Iso4217Test.class.getResource(resource).toURI())).stream()
        .filter(line -> !line.isBlank())
        .toList();
  }
}
