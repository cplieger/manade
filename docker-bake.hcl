# The images below images/, for "docker buildx bake": all of them from one commit, each on
# the one that its FROM line names. The image of manade itself is the Dockerfile beside this.
group "default" {
  targets = ["runner-base", "runner-build", "runner-browser", "runner-docker", "host"]
}

target "both" {
  platforms = ["linux/amd64", "linux/arm64"]
}

target "runner-base" {
  inherits   = ["both"]
  dockerfile = "images/runner-base/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-runner-base:dev"]
}

target "runner-build" {
  inherits   = ["both"]
  dockerfile = "images/runner-build/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-runner-build:dev"]
  contexts   = { "ghcr.io/escarcelle/manade-runner-base:dev" = "target:runner-base" }
}

target "runner-browser" {
  inherits   = ["both"]
  dockerfile = "images/runner-browser/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-runner-browser:dev"]
  contexts   = { "ghcr.io/escarcelle/manade-runner-build:dev" = "target:runner-build" }
}

target "runner-docker" {
  inherits   = ["both"]
  dockerfile = "images/runner-docker/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-runner-docker:dev"]
  contexts   = { "ghcr.io/escarcelle/manade-runner-build:dev" = "target:runner-build" }
}

target "host" {
  inherits   = ["both"]
  dockerfile = "images/host/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-host:dev"]
}
