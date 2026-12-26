# 「[Fable 5.2] The ci workflow, emitted to .github/workflows/ci.yml and never edited by hand:」
#   「[Fable 5.2] nix eval --json --file ci/ci.nix | jq . > .github/workflows/ci.yml」
{
  name = "ci";
  on = {
    push = { };
    pull_request = { };
  };
  jobs = {
    # "what if i want to kind of lock down things that are like the boundary about aws-cost-monitoring-service ?"
    # 「[Fable 5.2] buf checks proto/awscost: it builds, lints, is formatted, and breaks no reader of main's.」
    # 「[Fable 5.2] awscost/ is what proto/awscost generates, and nothing else: generated again here, it is the same.」
    awscost = {
      runs-on = "ubuntu-latest";
      steps = [
        { uses = "actions/checkout@v5"; }
        {
          uses = "actions/setup-go@v6";
          "with".go-version-file = "awscost/go.mod";
        }
        {
          uses = "bufbuild/buf-action@v1";
          "with" = {
            version = "1.76.0";
            lint = true;
            format = true;
            push = false;
            pr_comment = false;
          };
        }
        {
          working-directory = "awscost";
          run = ''
            go generate ./...
            git diff --exit-code -- .
            test -z "$(git status --porcelain -- .)"
            go vet ./...
          '';
        }
      ];
    };
    # 「[Fable 5.2] The lambda writes what proto/awscost says, and its tests hold it to that.」
    lambda = {
      runs-on = "ubuntu-latest";
      steps = [
        { uses = "actions/checkout@v5"; }
        {
          uses = "actions/setup-go@v6";
          "with".go-version-file = "lambda/go.mod";
        }
        {
          working-directory = "lambda";
          run = ''
            test -z "$(gofmt -l .)"
            go vet ./...
            go test ./...
          '';
        }
      ];
    };
    # 「[Fable 5.2] Every workflow is what its nix says.」
    workflows = {
      runs-on = "ubuntu-latest";
      steps = [
        { uses = "actions/checkout@v5"; }
        { uses = "cachix/install-nix-action@v31"; }
        {
          run = ''
            for f in ci/*.nix; do
              nix eval --json --file "$f" | jq . | diff - ".github/workflows/$(basename "$f" .nix).yml"
            done
          '';
        }
      ];
    };
  };
}
