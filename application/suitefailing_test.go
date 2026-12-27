package application_test

import (
	"reflect"
	"testing"

	"github.com/Jonathan-A-White/millwright/application"
)

// A vitest suite that failed whole, by an import or a hook, ran no test, so its
// line names none: the `[ src/a.test.ts ]` after the file is no test's name
// (mw-gq6.2312).
func TestFailingFilesNamesNoTestForAVitestSuiteFailure(t *testing.T) {
	for name, header := range map[string]string{
		"the suite line":           " FAIL  src/a.test.ts [ src/a.test.ts ]\n",
		"a project's suite":        " FAIL  |web| src/a.test.ts [ src/a.test.ts ]\n",
		"coloured, as vitest says": "\x1b[31m FAIL \x1b[39m |web| src/a.test.ts\x1b[2m [ src/a.test.ts ]\x1b[22m\n",
	} {
		got := application.FailingFiles(header +
			"Error: Cannot find module './gone'\n" +
			" ❯ src/a.test.ts:1:1\n")
		want := []application.FailedFile{{File: "src/a.test.ts", Error: "Error: Cannot find module './gone'\n❯ src/a.test.ts:1:1"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v\nwant %+v", name, got, want)
		}
	}
}
