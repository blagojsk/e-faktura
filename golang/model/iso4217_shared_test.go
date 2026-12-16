package model_test

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	efaktura "github.com/blagojsk/e-faktura/golang"
	"github.com/blagojsk/e-faktura/golang/model"
)

func TestIso4217_aPaymentCurrencyIsAcceptedOrRefusedAsTheSharedCasesSay(t *testing.T) {
	file, err := os.Open(filepath.Join("..", "..", "testdata", "iso4217", "payment-currencies.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	cases := 0
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		verdict, code, _ := strings.Cut(scanner.Text(), " ")
		cases++
		_, err := model.NewCurrency(code)
		_, paymentErr := model.NewPayment(model.PaymentFields{Currency: model.Currency(code)})
		switch verdict {
		case "accept":
			if err != nil || paymentErr != nil {
				t.Errorf("%s: NewCurrency %v, NewPayment %v, want accepted", code, err, paymentErr)
			}
		case "refuse":
			want := "Not an ISO 4217 currency code: " + strconv.Quote(code)
			if !errors.Is(err, efaktura.ErrInvalidArgument) || err.Error() != want {
				t.Errorf("%s: NewCurrency %v, want %q", code, err, want)
			}
			if !errors.Is(paymentErr, efaktura.ErrInvalidArgument) || paymentErr.Error() != want {
				t.Errorf("%s: NewPayment %v, want %q", code, paymentErr, want)
			}
		default:
			t.Fatalf("unknown verdict %q", verdict)
		}
	}
	if err := scanner.Err(); err != nil || cases == 0 {
		t.Fatalf("read %d cases: %v", cases, err)
	}
}
