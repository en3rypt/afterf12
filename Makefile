MACOS_MIN   := 13.0
CGO_CFLAGS  := -O2 -g -mmacosx-version-min=$(MACOS_MIN)
CGO_LDFLAGS := -O2 -g -mmacosx-version-min=$(MACOS_MIN)
export CGO_CFLAGS CGO_LDFLAGS
export GOFLAGS += -buildvcs=false
BIN       := bin/afterf12
# A figure to watch, not a limit: the build says when the program is above it.
MAX_BIN   := 10485760
# Figures to watch, not limits. Those without _SRC are of what is downloaded.
MAX_PHONE     := 32768
MAX_PHONE_SRC := 83968
MAX_SETUP     := 6144
MAX_SETUP_SRC := 16384
MAX_EXTRA     := 61440
MAX_EXTRA_ONE := 8192
MAX_EXTRA_SRC := 24576
MAX_AHEAD     := 28672
# Drawn by the editor and the setup page only. No phone file names them (rule 160).
NOT_PHONE := web/shared/tokens.css
# What a phone loads by itself in the first minute after the first load: what must be there when the connection is gone
# or slow, and what runs by itself. Every other page is loaded when it is opened (web/phone/app.js, warm).
#   tiles              the live tiles that are on the screen
#   alerts             the news and the sound of the first state
#   frame              the frame of every page below
#   why                "Not sure": opened when the connection has just failed
#   request, answer,   a request waits for a short while only: it and every part of its answering
#   more, after, question
#   check, link        "What to check", for a computer that can't be reached
#   rest               the clock that closes pages and dims the deck, also without the computer
AHEAD     := tiles.js tiles.css alerts.js frame.js frame.css why.js request.js request.css answer.css more.js \
	after.js question.js question.css check.js link.css rest.js rest.css
# A page file as the program sends it, without its comments (internal/httpd,
# withoutComments), and its size packed.
SENT      := perl -0777 -pe 'if ($$ARGV =~ /\.js$$/) { s{^[ \t]*//[^\r\n]*}{}mg } \
	elsif ($$ARGV =~ /\.css$$/) { s{/\*.*?(\*/|\z)}{$$& =~ tr/\n//cdr}ges }'
sent       = $$($(SENT) $$f | gzip -9 -c | wc -c)
SRC      := cmd internal web test
WEB_DIRS  := shared phone extra admin setup

.PHONY: build pack test-packed test check fmt vet windows lint-web size-web mock app dmg e2e clean

build: pack
	mkdir -p bin
	go build -tags packed -trimpath -ldflags "-s -w" -o $(BIN) ./cmd/deck
	@n=$$(wc -c < $(BIN)); echo "$(BIN): $$n bytes"; \
	test $$n -le $(MAX_BIN) || echo "$(BIN): above the figure to watch, $(MAX_BIN) bytes"

# The page files as they are, only packed, so that the program is smaller.
pack:
	@rm -rf web/packed
	@for d in $(WEB_DIRS); do \
	  mkdir -p web/packed/$$d || exit 1; \
	  for f in web/$$d/*; do gzip -9 -n -c $$f > web/packed/$$d/$${f##*/}.gz || exit 1; done; \
	done

test-packed: pack
	go vet -tags packed ./web
	go test -count=1 -tags packed -run '^TestPacked$$' ./web

test:
	go test -race -p 4 ./...

fmt:
	@out=$$(gofmt -l $(SRC)); test -z "$$out" || { echo "gofmt needed:"; echo "$$out"; exit 1; }

vet:
	go vet ./...

windows:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build ./...

lint-web:
	@! grep -rnE '(inner|outer)HTML|insertAdjacentHTML|document\.write|createContextualFragment|DOMParser|srcdoc|(^|[^A-Za-z0-9_])eval\(|new Function' web --include='*.js' --include='*.html'
	@! grep -rnE '<[^>]*[[:space:]](on[a-z]+|style)[[:space:]]*=|<style|<script>|<script type="module">' web --include='*.html'
	@! grep -rnE 'https?://|@import|backdrop-filter' web --include='*.html' --include='*.css'
	@# The stylesheet of a page may also lay one of the look's shadows on, as a token: box-shadow: var(--…). Such a
	@# declaration is taken out of its line before the line is looked at.
	@! grep -rnE 'gradient\(|box-shadow' web/shared web/phone web/extra web/setup --include='*.html' --include='*.css' | grep -vE '^web/(extra/mono|extra/frame|extra/rest|shared/deck)\.css:' \
	  | sed -E -e :a -e '/^web\/extra\/[^:]*\.css:/s/box-shadow: *var\(--[a-z0-9-]+\)(, *var\(--[a-z0-9-]+\))* *([;}]|$$)/\2/' -e ta | grep -E 'gradient\(|box-shadow'
	@! grep -rnE '#[0-9A-Fa-f]{3,8}([^A-Za-z0-9_-]|$$)' web/phone web/extra web/admin web/setup --include='*.css' | grep -vE '^web/(extra/mono|extra/rest|admin/theme)\.css:'

size-web:
	@n=0; m=0; for f in $(filter-out $(NOT_PHONE),$(wildcard web/phone/* web/shared/*)); do \
	  case $$f in *.mp4) s=$$(wc -c < $$f); t=$$s;; *) s=$(sent); t=$$(gzip -9 -c $$f | wc -c);; esac; \
	  n=$$((n+s)); m=$$((m+t)); done; \
	r=$$(cat $(filter-out $(NOT_PHONE),$(wildcard web/phone/* web/shared/*)) | wc -c); \
	echo "phone page: $$n bytes to download ($$m as stored), $$r bytes of source"; \
	test $$n -le $(MAX_PHONE) || echo "phone page: above the figure to watch, $(MAX_PHONE) bytes"; \
	test $$r -le $(MAX_PHONE_SRC) || echo "phone page: source above the figure to watch, $(MAX_PHONE_SRC) bytes"
	@n=0; m=0; for f in web/setup/*; do \
	  s=$(sent); t=$$(gzip -9 -c $$f | wc -c); \
	  n=$$((n+s)); m=$$((m+t)); done; \
	r=$$(cat web/setup/* | wc -c); \
	echo "setup page: $$n bytes to download ($$m as stored), $$r bytes of source"; \
	test $$n -le $(MAX_SETUP) || echo "setup page: above the figure to watch, $(MAX_SETUP) bytes"; \
	test $$r -le $(MAX_SETUP_SRC) || echo "setup page: source above the figure to watch, $(MAX_SETUP_SRC) bytes"
	@n=0; m=0; for f in web/extra/*; do \
	  case $$f in *.mp4) s=$$(($$(wc -c < $$f))); t=$$s;; \
	    *) s=$$(($(sent))); t=$$(($$(gzip -9 -c $$f | wc -c)));; esac; r=$$(($$(wc -c < $$f))); \
	  echo "$$f: $$s bytes to download ($$t as stored), $$r bytes of source"; \
	  test $$s -le $(MAX_EXTRA_ONE) || echo "$$f: above the figure to watch, $(MAX_EXTRA_ONE) bytes"; \
	  test $$r -le $(MAX_EXTRA_SRC) || echo "$$f: source above the figure to watch, $(MAX_EXTRA_SRC) bytes"; \
	  case " $(NOT_PHONE) " in *" $$f "*) ;; *) n=$$((n+s)); m=$$((m+t));; esac; done; \
	echo "web/extra: $$n bytes to download ($$m as stored)"; \
	test $$n -le $(MAX_EXTRA) || echo "web/extra: above the figure to watch, $(MAX_EXTRA) bytes"
	@n=0; m=0; for f in $(wildcard $(addprefix web/extra/,$(AHEAD))); do \
	  s=$(sent); t=$$(gzip -9 -c $$f | wc -c); n=$$((n+s)); m=$$((m+t)); done; \
	echo "loaded ahead: $$n bytes to download ($$m as stored)"; \
	test $$n -le $(MAX_AHEAD) || echo "loaded ahead: above the figure to watch, $(MAX_AHEAD) bytes"
	@n=0; m=0; for f in $(NOT_PHONE); do s=$(sent); t=$$(gzip -9 -c $$f | wc -c); n=$$((n+s)); m=$$((m+t)); done; \
	echo "for the editor and the setup page only: $$n bytes ($$m as stored)"
	@n=0; m=0; for f in web/admin/*; do s=$(sent); t=$$(gzip -9 -c $$f | wc -c); n=$$((n+s)); m=$$((m+t)); done; \
	echo "web/admin: $$n bytes packed ($$m as stored)"

check: fmt vet test windows lint-web size-web test-packed

mock:
	go run ./cmd/mockdeck

app: build
	@test -f packaging/build.sh || { echo "packaging/build.sh is missing (task B1)"; exit 1; }
	sh packaging/build.sh $(BIN) build

dmg: app
	sh packaging/dmg.sh

e2e: build
	go test -count=1 -p 1 -tags e2e ./test/e2e/...

clean:
	rm -rf bin build web/packed
