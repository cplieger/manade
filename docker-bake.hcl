# The images below images/, for "docker buildx bake": all of them from one commit, each on
# the one that its FROM line names. The image of manade itself is the Dockerfile beside this.
group "default" {
  targets = ["runner-base", "runner-build", "runner-browser", "runner-docker", "host"]
}

target "runner-base" {
  dockerfile = "images/runner-base/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-runner-base:dev"]
}

target "runner-build" {
  dockerfile = "images/runner-build/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-runner-build:dev"]
  contexts   = { "ghcr.io/escarcelle/manade-runner-base:dev" = "target:runner-base" }
}

target "runner-browser" {
  dockerfile = "images/runner-browser/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-runner-browser:dev"]
  contexts   = { "ghcr.io/escarcelle/manade-runner-build:dev" = "target:runner-build" }
}

target "runner-docker" {
  dockerfile = "images/runner-docker/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-runner-docker:dev"]
  contexts   = { "ghcr.io/escarcelle/manade-runner-build:dev" = "target:runner-build" }
}

target "host" {
  dockerfile = "images/host/Dockerfile"
  tags       = ["ghcr.io/escarcelle/manade-host:dev"]
}
