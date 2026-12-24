#!/usr/bin/env bash
set -euo pipefail

perl -CSDA -e '
use strict;
use warnings;
use File::Basename qw(dirname);
use File::Spec;

my @LANGS = qw(en ru fr es de uk ja);
my @DOCS  = qw(README.md QUICKSTART.md MODULES.md BACKGROUNDS.md EVENTS.md ACCOUNTS.md SECURITY.md CLOUDFLARE.md HIDE-ORIGIN-IP.md SEO.md CONFIGURATION.md TROUBLESHOOTING.md);
my @MODULE_IDS = ();
if (opendir(my $dh, "internal/modules")) {
  @MODULE_IDS = sort grep { $_ !~ /^\./ && -d "internal/modules/$_" } readdir($dh);
  closedir($dh);
}
if (!@MODULE_IDS) {
  err("no modules found under internal/modules/");
}
my @ALL_FILES = (
  "README.md",
  "CHANGELOG.md",
  "SECURITY.md",
  "CONTRIBUTING.md",
  "CODE_OF_CONDUCT.md",
  "AGENTS.md",
  ".github/pull_request_template.md",
  "docs/SCREENSHOTS.md",
  "docs/RELEASE.md",
  "docs/DATABASE.md",
  "docs/AUTHENTICATION.md",
  "docs/BACKUPS.md",
  "docs/_templates/MODULE.md",
  "docs/_templates/PROMPT-REPORT.md",
  "docs/i18n/GLOSSARY.md",
  "docs/i18n/README.md"
);
for my $l (@LANGS) {
  for my $d (@DOCS) {
    push @ALL_FILES, "docs/$l/$d";
  }
  for my $m (@MODULE_IDS) {
    push @ALL_FILES, "docs/$l/modules/$m.md";
  }
}

my $errors = 0;
sub err {
  my ($msg) = @_;
  print STDERR "DOCS ERROR: $msg\n";
  $errors++;
}

sub read_utf8 {
  my ($path) = @_;
  open my $fh, "<:encoding(UTF-8)", $path or do {
    err("cannot read $path: $!");
    return "";
  };
  local $/;
  my $text = <$fh>;
  close $fh;
  $text =~ s/\r\n/\n/g if defined $text;
  return $text // "";
}

for my $req (@ALL_FILES, ".env.example", "internal/config/config.go", "docker-compose.quickstart.yml") {
  if (!-f $req) {
    err("missing required file: $req");
  }
}

sub github_slug {
  my ($heading) = @_;
  my $s = $heading;
  $s =~ s/\[([^\]]*)\]\([^)]*\)/$1/g;
  $s =~ s/`([^`]*)`/$1/g;
  $s = lc($s);
  $s =~ s/[^\p{L}\p{N} _-]//g;
  $s =~ s/ /-/g;
  return $s;
}

sub parse_doc {
  my ($path) = @_;
  my $raw = read_utf8($path);
  my @lines = split /\n/, $raw, -1;
  my $in_fence = 0;
  my $fence_buf = "";
  my @fences;
  my @headings;
  my %anchors;
  my %seen_slugs;
  my @links;

  for (my $i = 0; $i < @lines; $i++) {
    my $line = $lines[$i];
    if ($line =~ /^```/) {
      if ($in_fence) {
        push @fences, $fence_buf;
        $fence_buf = "";
        $in_fence = 0;
      } else {
        $in_fence = 1;
        $fence_buf = "$line\n";
      }
      next;
    }
    if ($in_fence) {
      $fence_buf .= "$line\n";
      next;
    }
    if ($line =~ /^(#{1,6})\s+(.+?)\s*$/) {
      my ($lvl, $title) = (length($1), $2);
      push @headings, { level => $lvl, title => $title, line => $i + 1 };
      my $base = github_slug($title);
      my $slug = $base;
      if (exists $seen_slugs{$base}) {
        $seen_slugs{$base}++;
        $slug = "$base-$seen_slugs{$base}";
      } else {
        $seen_slugs{$base} = 0;
      }
      $anchors{$slug} = 1;
    }
    while ($line =~ /\[[^\]]*\]\(([^)\s]+)\)/g) {
      push @links, { target => $1, line => $i + 1 };
    }
  }
  return {
    raw      => $raw,
    lines    => \@lines,
    fences   => \@fences,
    headings => \@headings,
    anchors  => \%anchors,
    links    => \@links,
  };
}

my %parsed;
for my $f (@ALL_FILES) {
  next unless -f $f;
  $parsed{$f} = parse_doc($f);
}

# 1. Verify all relative links and #anchor fragments
for my $f (@ALL_FILES) {
  next unless exists $parsed{$f};
  my $dir = dirname($f);
  for my $lnk (@{ $parsed{$f}{links} }) {
    my $target = $lnk->{target};
    my $lno    = $lnk->{line};
    next if $target =~ m{^(?:https?://|mailto:)};

    my ($path_part, $anchor_part) = split /#/, $target, 2;
    my $resolved;
    if (!defined $path_part || $path_part eq "") {
      $resolved = $f;
    } else {
      $resolved = File::Spec->canonpath($dir eq "." ? $path_part : "$dir/$path_part");
      $resolved =~ s{\\}{/}g;
      if (!-e $resolved) {
        err("broken relative link in $f:$lno -> $target (resolved: $resolved)");
        next;
      }
    }

    if (defined $anchor_part && $anchor_part ne "") {
      my $target_doc = $parsed{$resolved};
      if (!defined $target_doc && -f $resolved && $resolved =~ /\.md$/i) {
        $target_doc = $parsed{$resolved} = parse_doc($resolved);
      }
      if (defined $target_doc && !exists $target_doc->{anchors}{$anchor_part}) {
        err("broken anchor #$anchor_part in $f:$lno -> $resolved");
      }
    }
  }
}

# 2. Verify 7-language switchers at the top of README.md and every docs/<lang>/<doc>.md
my $root_top = join("\n", @{ $parsed{"README.md"}{lines} }[0 .. 4]);
for my $l (@LANGS) {
  my $want = $l eq "en" ? "(README.md)" : "(docs/$l/README.md)";
  if (index($root_top, $want) < 0) {
    err("README.md missing language switcher link $want in header");
  }
}
for my $l (@LANGS) {
  for my $d (@DOCS) {
    my $f = "docs/$l/$d";
    next unless exists $parsed{$f};
    my $top = join("\n", @{ $parsed{$f}{lines} }[0 .. 4]);
    for my $alt (@LANGS) {
      my $want = "(../$alt/$d)";
      if (index($top, $want) < 0) {
        err("$f missing language switcher link $want in header");
      }
    }
  }
  for my $m (@MODULE_IDS) {
    my $f = "docs/$l/modules/$m.md";
    next unless exists $parsed{$f};
    my $top = join("\n", @{ $parsed{$f}{lines} }[0 .. 4]);
    for my $alt (@LANGS) {
      my $want = "(../../$alt/modules/$m.md)";
      if (index($top, $want) < 0) {
        err("$f missing language switcher link $want in header");
      }
    }
  }
}

# 3. Structural parity (heading counts/levels + byte-identical fenced code blocks + translated headings)
my %prose_stop_words = map { lc($_) => 1 } qw(
  a an and are at be by can do does for from go had has have how i if in into is it its
  more my new no not of on or our out over own page path run see set should so step steps
  that the their them then there these this to up us use what when where which who why will with without you your
  available choose common comparison complete configuring creating Deployment direct error errors failure fails
  fast feature features first following guide guidelines honest infrastructure integration issues leakage limits
  local minimal mode modes monitoring order overview path paths preparation production quick quickstart recovery
  reduction reference regular rules running server setup start steps structure summary threat troubleshooting verify warning wrong
);

my @PAIR_DOCS = (
  (map { { en => "docs/en/$_", rel => $_, mod => 0 } } @DOCS),
  (map { { en => "docs/en/modules/$_.md", rel => "modules/$_.md", mod => 1 } } @MODULE_IDS),
);

for my $pair (@PAIR_DOCS) {
  my $en_file = $pair->{en};
  next unless exists $parsed{$en_file};
  my $en_h = $parsed{$en_file}{headings};
  my $en_c = $parsed{$en_file}{fences};

  if ($pair->{mod}) {
    my $h2_count = scalar(grep { $_->{level} == 2 } @$en_h);
    if ($h2_count < 12) {
      err("$en_file has only $h2_count H2 sections (docs/_templates/MODULE.md requires >= 12)");
    }
  }

  for my $l (@LANGS) {
    next if $l eq "en";
    my $f = "docs/$l/$pair->{rel}";
    next unless exists $parsed{$f};
    my $h = $parsed{$f}{headings};
    my $c = $parsed{$f}{fences};

    if (scalar(@$h) != scalar(@$en_h)) {
      err("$f has " . scalar(@$h) . " headings, expected " . scalar(@$en_h) . " matching $en_file");
    } else {
      for my $idx (0 .. $#$en_h) {
        if ($h->[$idx]{level} != $en_h->[$idx]{level}) {
          err("$f heading #$idx level H$h->[$idx]{level} does not match $en_file H$en_h->[$idx]{level}");
        }
      }
    }

    if (scalar(@$c) != scalar(@$en_c)) {
      err("$f has " . scalar(@$c) . " fenced code blocks, expected " . scalar(@$en_c) . " matching $en_file");
    } else {
      for my $idx (0 .. $#$en_c) {
        if ($c->[$idx] ne $en_c->[$idx]) {
          err("$f fenced code block #" . ($idx + 1) . " differs from $en_file (code blocks must stay identical)");
        }
      }
    }

    # Check non-English headings and long prose paragraphs were not left untranslated in English
    for my $hd (@$h) {
      my $title = $hd->{title};
      next if $title =~ /[^\x00-\x7F]/; # contains Cyrillic, accented Latin, or Japanese
      my @words = ($title =~ /([A-Za-z]+)/g);
      my $english_prose_hits = 0;
      for my $w (@words) {
        $english_prose_hits++ if exists $prose_stop_words{lc($w)};
      }
      if ($english_prose_hits >= 2) {
        err("$f:$hd->{line} appears to leave an English heading untranslated: $title");
      }
    }
    my $in_prose_fence = 0;
    my $ln = 0;
    for my $raw_line (@{ $parsed{$f}{lines} }) {
      $ln++;
      if ($raw_line =~ /^```/) {
        $in_prose_fence = !$in_prose_fence;
        next;
      }
      next if $in_prose_fence;
      next if $raw_line =~ /^\s*[#|>]/ || $raw_line =~ /[^\x00-\x7F]/;
      my $stripped = $raw_line;
      $stripped =~ s/`[^`]*`//g;
      $stripped =~ s/\[([^\]]*)\]\([^)]*\)/$1/g;
      next if length($stripped) < 85;
      my @pwords = ($stripped =~ /([A-Za-z]+)/g);
      my $hits = 0;
      for my $pw (@pwords) {
        $hits++ if exists $prose_stop_words{lc($pw)};
      }
      if ($hits >= 6) {
        err("$f:$ln appears to leave an untranslated English paragraph");
      }
    }
  }
}

# 4. Env var parity across config.go, .env.example, and docs/<lang>/CONFIGURATION.md
my $cfg = read_utf8("internal/config/config.go");
my $env_ex = read_utf8(".env.example");
my %vars = map { $_ => 1 } (
  $cfg =~ /"(SIMPLECMS_[A-Z0-9_]+)"/g,
  qw(CLOUDFLARE_TUNNEL_TOKEN CADDYFILE SIMPLECMS_ORIGIN_AUTH_TOKEN SIMPLECMS_DOMAIN)
);
for my $v (sort keys %vars) {
  if (index($env_ex, "$v=") < 0) {
    err("env var $v missing from .env.example");
  }
  for my $l (@LANGS) {
    my $cf = "docs/$l/CONFIGURATION.md";
    next unless exists $parsed{$cf};
    if (index($parsed{$cf}{raw}, $v) < 0) {
      err("env var $v missing from $cf");
    }
  }
}

# 5. Enforce AGENTS.md conciseness budget (<= 200 lines)
if (exists $parsed{"AGENTS.md"}) {
  my $agents_lines = scalar(@{ $parsed{"AGENTS.md"}{lines} });
  if ($agents_lines > 200) {
    err("AGENTS.md has $agents_lines lines (max 200 lines)");
  }
}

if ($errors > 0) {
  print STDERR "Documentation verification failed with $errors error(s).\n";
  exit 1;
}
print "Documentation links, anchors, 7-lang parity, and env var parity: OK\n";
'
