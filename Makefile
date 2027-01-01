MACOS_MIN   := 13.0
CGO_CFLAGS  := -O2 -g -mmacosx-version-min=$(MACOS_MIN)
CGO_LDFLAGS := -O2 -g -mmacosx-version-min=$(MACOS_MIN)
export CGO_CFLAGS CGO_LDFLAGS
export GOFLAGS += -buildvcs=false
BIN       := bin/afterf12
# A figure to watch, not a limit: the build says when the program is above it.
MAX_BIN   := 10485760
# Figures to watch, not limits.
MAX_PHONE     := 32768
MAX_PHONE_SRC := 83968
MAX_SETUP     := 6144
MAX_SETUP_SRC := 16384
MAX_EXTRA     := 61440
MAX_EXTRA_ONE := 8192
MAX_EXTRA_SRC := 24576
MAX_AHEAD     := 28672
# Drawn by today's editor and the setup page only. No phone file names them
# (rule 160). They go with the editor's new deck.
NOT_PHONE := web/shared/tokens.css web/shared/keys.css web/extra/widgets.js web/extra/widgets.css web/extra/look.css
# What a phone loads by itself in the first minute after the first load.
AHEAD     := tiles.js tiles.css alerts.js frame.js frame.css request.js request.css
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
	@! grep -rnE 'https?://|@import|backdrop-filter' web --include='*.html' --include='*.css' | grep -v '^web/extra/look\.css:'
	@! grep -rnE 'gradient\(|box-shadow' web/shared web/phone web/extra web/setup --include='*.html' --include='*.css' | grep -vE '^web/(extra/look|extra/mono|extra/frame|shared/deck)\.css:'
	@! grep -rnE '#[0-9A-Fa-f]{3,8}([^A-Za-z0-9_-]|$$)' web/phone web/extra web/admin web/setup --include='*.css' | grep -vE '^web/(extra/look|extra/mono|admin/theme)\.css:'
	@! grep -nE 'https?://|@import|url\(' web/extra/look.css

size-web:
	@n=0; for f in $(filter-out $(NOT_PHONE),$(wildcard web/phone/* web/shared/*)); do \
	  case $$f in *.mp4) s=$$(wc -c < $$f);; *) s=$$(gzip -9 -c $$f | wc -c);; esac; \
	  n=$$((n+s)); done; \
	r=$$(cat $(filter-out $(NOT_PHONE),$(wildcard web/phone/* web/shared/*)) | wc -c); \
	echo "phone page: $$n bytes to download, $$r bytes of source"; \
	test $$n -le $(MAX_PHONE) || echo "phone page: above the figure to watch, $(MAX_PHONE) bytes"; \
	test $$r -le $(MAX_PHONE_SRC) || echo "phone page: source above the figure to watch, $(MAX_PHONE_SRC) bytes"
	@n=0; for f in web/setup/*; do \
	  s=$$(gzip -9 -c $$f | wc -c); \
	  n=$$((n+s)); done; \
	r=$$(cat web/setup/* | wc -c); \
	echo "setup page: $$n bytes to download, $$r bytes of source"; \
	test $$n -le $(MAX_SETUP) || echo "setup page: above the figure to watch, $(MAX_SETUP) bytes"; \
	test $$r -le $(MAX_SETUP_SRC) || echo "setup page: source above the figure to watch, $(MAX_SETUP_SRC) bytes"
	@n=0; for f in web/extra/*; do \
	  case $$f in *.mp4) s=$$(($$(wc -c < $$f)));; *) s=$$(($$(gzip -9 -c $$f | wc -c)));; esac; r=$$(($$(wc -c < $$f))); \
	  echo "$$f: $$s bytes to download, $$r bytes of source"; \
	  test $$s -le $(MAX_EXTRA_ONE) || echo "$$f: above the figure to watch, $(MAX_EXTRA_ONE) bytes"; \
	  test $$r -le $(MAX_EXTRA_SRC) || echo "$$f: source above the figure to watch, $(MAX_EXTRA_SRC) bytes"; \
	  case " $(NOT_PHONE) " in *" $$f "*) ;; *) n=$$((n+s));; esac; done; \
	echo "web/extra: $$n bytes to download"; \
	test $$n -le $(MAX_EXTRA) || echo "web/extra: above the figure to watch, $(MAX_EXTRA) bytes"
	@n=0; for f in $(wildcard $(addprefix web/extra/,$(AHEAD))); do s=$$(gzip -9 -c $$f | wc -c); n=$$((n+s)); done; \
	echo "loaded ahead: $$n bytes to download"; \
	test $$n -le $(MAX_AHEAD) || echo "loaded ahead: above the figure to watch, $(MAX_AHEAD) bytes"
	@n=0; for f in $(NOT_PHONE); do s=$$(gzip -9 -c $$f | wc -c); n=$$((n+s)); done; \
	echo "for the editor only: $$n bytes"
	@n=0; for f in web/admin/*; do s=$$(gzip -9 -c $$f | wc -c); n=$$((n+s)); done; \
	echo "web/admin: $$n bytes packed"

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
