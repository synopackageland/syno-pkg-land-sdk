#!/bin/sh
# synopkgland executor control
set -eu
umask 77
export PATH=/usr/bin:/bin
p=@PACKAGE@
q=/var/packages/$p
s=$q/target/executor
r=/usr/local/etc/synopkgland/$p
d=$r/runtime
o="--package $p"
refuse(){ rm -f "$d/.executor" "$d/.policy.json";logger -t synopkgland "$p: $1";exit 1;}
# v checks an executor and policy pair against the approved pins.
v(){ echo "@EXECUTOR_DIGEST@  $1executor
@POLICY_DIGEST@  $1policy.json"|sha256sum -c - >/dev/null 2>&1;}
mkdir -p -m 700 "$d"
[ "$(find "$d" -maxdepth 0 -uid 0 -type d -perm 700)" = "$d" ]
a=$(cat "$q/var/executor/control")
case "$a" in start|stop|purge) ;; *) exit 1;; esac
cd "$d"
rm -f .executor .policy.json
# The package's copies are installed only when they are the approved ones.
if [ "$a" != stop ] && cp "$s/executor" .executor && cp "$s/policy.json" .policy.json && v .; then
chmod 700 .executor
if [ "$a" = purge ]; then
[ -e executor ] && v "" && { rm -f .executor .policy.json; exec ./executor control purge $o; }
exec ./.executor control purge $o
fi
rm -f executor.approved withdrawn.json
for f in executor policy.json; do mv ".$f" "$f"; done
./executor install-root $o
exec ./executor control start $o
fi
rm -f .executor .policy.json
# Otherwise the verified approved runtime serves, stops or purges.
v "" || refuse digest
exec ./executor control "$a" $o
