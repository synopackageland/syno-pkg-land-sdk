#!/bin/sh
# synopkgland executor boot
set -eu
umask 77
export PATH=/usr/bin:/bin
p=@PACKAGE@
q=/var/packages/$p
r=/usr/local/etc/synopkgland/$p
d=$r/runtime
o="--package $p"
a=purge
if [ -d $q ];then
a=start
[ "$(cat $q/var/executor/control)" != purge ] || { a=purge;[ -e $d ] || [ -L $d ] || { logger purged;exit 0;};}
else [ -d $r ] || exit 0;fi
mkdir -p -m 700 $d
[ "$(find $d -maxdepth 0 -uid 0 -type d -perm 700)" = $d ]
cd $d
# Root runs only the approved runtime; nothing is copied from the package.
echo "@EXECUTOR_DIGEST@  executor
@POLICY_DIGEST@  policy.json"|sha256sum -c - >/dev/null||{ logger digest;exit 1;}
exec ./executor control $a $o
