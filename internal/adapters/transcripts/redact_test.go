package transcripts

import (
	"strings"
	"testing"
)

func TestRedact(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		`curl -H "Authorization: Bearer abc.def"`:           `curl -H "Authorization: [masqué]"`,
		`export GITHUB_TOKEN=ghp_xxxxxxxxxxxxxxxxxxxx`:      `export GITHUB_TOKEN=[masqué]`,
		`mysql -u root -pS3cret db`:                         `mysql -u root -p[masqué] db`,
		`password: hunter2`:                                 `password: [masqué]`,
		`key sk-ant-api03-abcdefghijklmnop`:                 `key [masqué]`,
		`sha 0123456789abcdef0123456789abcdef01234567`:      `sha [masqué]`,
		`blob QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVphYmNkZWZn`: `blob [masqué]`,
		`curl -u admin:hunter2 https://x`:                   `curl -u admin:[masqué] https://x`,
		`git clone https://bob:S3cretPass@host/r.git`:       `git clone https://bob:[masqué]@host/r.git`,
		`sshpass -p S3cret ssh host`:                        `sshpass -p [masqué] ssh host`,
		`docker login -u me -p S3cret reg`:                  `docker login -u me -p [masqué] reg`,
		`psql --password S3cret`:                            `psql --password [masqué]`,
		`export DB_PASS=abc`:                                `export DB_PASS=[masqué]`,
		`pass: abc`:                                         `pass: [masqué]`,
		`Bearer abcdefghij123456`:                           `Bearer [masqué]`,
		`aws AKIAIOSFODNN7EXAMPLE`:                          `aws [masqué]`,
		`export PGPASSWORD=Hunter2x`:                        `export PGPASSWORD=[masqué]`,
		`MYSQL_PWD=abc123 mysql`:                            `MYSQL_PWD=[masqué] mysql`,
		`export DBPASSWORD=s3cr3t`:                          `export DBPASSWORD=[masqué]`,
		`curl -u admin:hunter https://x`:                    `curl -u admin:[masqué] https://x`,
		`VAULT_TOKEN=s.AbCdEfGhIjKlMnOpQrStUvWx`:            `VAULT_TOKEN=[masqué]`,
		`vault login s.AbCdEfGhIjKlMnOpQrStUvWx`:            `vault login [masqué]`,
		`consumer_key: 'Ab3dEf6hIj9kLm2nOp5qRs8tUv1wXy4z'`:  `consumer_key: '[masqué]'`,
		`export PGPASSWORD=\!S3cr3tPass`:                    `export PGPASSWORD=[masqué]`,
		`DB_PASSWORD=Hunter\!2x`:                            `DB_PASSWORD=[masqué]`,
		// unchanged
		`ssh -p 2222 host`:              `ssh -p 2222 host`,
		`keyboard: azerty`:              `keyboard: azerty`,
		`monkey=banana`:                 `monkey=banana`,
		`docker run -p 8080:80 img`:     `docker run -p 8080:80 img`,
		`docker compose -p myproj up`:   `docker compose -p myproj up`,
		`docker run -u 1000:1000 img`:   `docker run -u 1000:1000 img`,
		`the --password flag`:           `the --password flag`,
		`passed: 12`:                    `passed: 12`,
		`bypass=true`:                   `bypass=true`,
		`pwd: /home/u`:                  `pwd: /home/u`,
		`max_tokens=4096`:               `max_tokens=4096`,
		`Bearer authentication is used`: `Bearer authentication is used`,
		`git switch fix/retry-timeout-on-kafka-consumer-123`: `git switch fix/retry-timeout-on-kafka-consumer-123`,
		`git log -p`:                              `git log -p`,
		`password reset flow is fixed`:            `password reset flow is fixed`,
		`https://git.example.com/projects/X`:      `https://git.example.com/projects/X`,
		`git commit -m "fix password reset flow"`: `git commit -m "fix password reset flow"`,
		`git show 0123abc4`:                       `git show 0123abc4`,
		`id 3f2504e0-4f89-11d3-9a0c-0305e82c3301`: `id 3f2504e0-4f89-11d3-9a0c-0305e82c3301`,
		`mysql -u root -p db`:                     `mysql -u root -p db`,
	}
	for in, want := range cases {
		if got := redact(in); got != want {
			t.Errorf("redact(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// Chaque forme doit cacher « S3cr3t », même quand le contexte (guillemets du shell, JSON, heredoc,
// concaténation) coupe la valeur en morceaux.
func TestRedactHidesSecret(t *testing.T) {
	t.Parallel()
	cases := []string{
		`curl -H "Authorization: Basic S3cr3t" https://x`,
		`http example.org Authorization:"Basic S3cr3t"`,
		`http example.org Authorization:'Token S3cr3t'`,
		`curl -d '{"Authorization": "Basic S3cr3t"}' https://x`,
		`curl -d "{\"Authorization\": \"Basic S3cr3t\"}" https://x`,
		`curl -H "X-Authorization: ApiKey S3cr3t" https://x`,
		`curl -H "Proxy-Authorization: AWS4-HMAC-SHA256 Credential=a, Signature=S3cr3t" https://x`,
		`curl -H "X-Authorization: Digest username=\"a\", response=\"S3cr3t\"" https://x`,
		`curl -H Authorization:\ ApiKey\ S3cr3t https://x`,
		`curl -H Authorization: Bearer "S3cr3t" https://x`,
		`curl -H Authorization: Basic 'S3cr3t' https://x`,
		`curl -H Authorization: Token token="S3cr3t" https://x`,
		`curl -H "Authorization: Basic \"S3cr3t\"" https://x`,
		`curl -H "Authorization: Bearer "S3cr3t https://x`,
		"curl -H 'Authorization: Basic\nS3cr3t' https://x",
		`h = {"Authorization": 'Basic ' + 'S3cr3t'}`,
		`curl -H 'Authorization: Bearer "S3cr3tS3cr3t"' https://x`,
		`echo bearer=S3cr3tS3cr3t`,
		`echo bearer:S3cr3tS3cr3t`,
		"echo Bearer S3cr3tS3cr3t",
		`export TOKEN="Bearer S3cr3tS3cr3t"`,
		`echo Bearer "S3cr3tS3cr3t"`,
		`curl -H "X-Auth: Bearer S3cr3tS3cr3t" https://x`,
		`echo bearer S3cr3tS3cr3t | wc`,
		"printf 'a\\r\\nAuthorization: Basic S3cr3t\\r\\n'",
		"cat <<EOF\nAuthorization: Basic S3cr3t\nEOF",
		`wget --header=Authorization:\ Bearer\ S3cr3t https://x`,
	}
	for _, in := range cases {
		if got := redact(in); strings.Contains(got, "S3cr3t") {
			t.Errorf("redact(%q) laisse le secret : %q", in, got)
		}
	}
}
