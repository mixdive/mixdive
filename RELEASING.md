# Releasing Mixdive

A release is a git tag. It publishes the server image, and a second step tells every running installation that it is out.

## 1. Prepare

- `config/version.go` holds the version (`const Version = "0.3.0"`). It is the only place the number is written down; the tag must equal it.
- `CHANGELOG.md` gets what changes for people upgrading.
- `DOCKERHUB.md` names the version in its tags section. Docker Hub's overview is pasted from it by hand, so paste it again after the release.
- Nothing else in the repository should still carry the old number: `git grep -n "<old version>" -- . ':!go.sum'`.

## 2. Verify

```bash
gofmt -l . ; go build ./... && go vet ./...
cd web && npm ci && npm run build && cd ..
MIXDIVE_TEST_MONGODB_URI=mongodb://localhost:27017 go test -race -count=1 ./...
```

The MongoDB-backed suites skip when no database answers. Count the skipped tests rather than trusting `ok`.

## 3. Tag

```bash
git tag v0.3.0 && git push origin v0.3.0
```

`.github/workflows/release.yml` refuses a tag that disagrees with `config.Version`, runs the tests against a MongoDB, then builds `linux/amd64` and `linux/arm64` in one pass and pushes `mixdive/mixdive:<version>` and `:latest` to Docker Hub, mirrored to `ghcr.io/mixdive/mixdive`. It only runs in the `mixdive/mixdive` repository.

Check the image before going further:

```bash
docker pull mixdive/mixdive:0.3.0
docker run --rm -d --name mixdive-check-mongo -p 27088:27017 mongo:7
docker run --rm -e MONGODB_URI=mongodb://host.docker.internal:27088/check -p 8080:8080 mixdive/mixdive:0.3.0 &
curl -s localhost:8080/health    # version and build
```

## 4. Announce it to running installations

Installations learn about a release from `https://docs.mixdive.com/version.json`, a static file published with the documentation site (`public/version.json` in its repository):

```json
{
  "version": "0.3.0",
  "released": "2026-12-15",
  "notes": "https://docs.mixdive.com/reference/version-history/#mixdive-server-v030"
}
```

`notes` points at the version-history heading: lowercased, spaces to hyphens, dots removed. Add that heading to the Version history page in the same change, build the docs and check the anchor exists in the built page.

**Publish this after the image.** A version file that names an image nobody can pull yet sends every installation to a failing `docker pull`.

A version that is not plain dotted numbers (`0.4.0-rc1`) never prompts anyone, so pre-releases can be tagged and pulled without announcing them.
