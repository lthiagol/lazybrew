class Lazybrew < Formula
  desc "Terminal UI for Homebrew"
  homepage "https://github.com/lthiagol/lazybrew"
  url "@URL@"
  sha256 "@SHA256@"
  license "MIT"

  depends_on "go" => :build

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w -X main.version=v#{version}"), "./cmd/lazybrew"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/lazybrew --version")
  end
end
