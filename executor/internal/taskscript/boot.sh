#!/bin/sh
# synopkgland executor boot
set -eu
umask 77
export PATH=/usr/bin:/bin
p=@PACKAGE@
q=/var/packages/$p
s=$q/target/executor
r=/usr/local/etc/synopkgland/$p
d=$r/runtime
o="--package $p"
v(){ echo "@EXECUTOR_DIGEST@  $1executor
@POLICY_DIGEST@  $1policy.json"|sha256sum -c - >/dev/null;}
a=purge
if [ -d $q ];then
a=start
[ "$(cat $q/var/executor/control)" != purge ] || { a=purge;[ -e $d ] || [ -L $d ] || { logger purged;exit 0;};}
else [ -d $r ] || exit 0;fi
mkdir -p -m 700 $d
[ "$(find $d -maxdepth 0 -uid 0 -type d -perm 700)" = $d ]
cd $d
if [ $a = start ]&&cp $s/executor .executor&&cp $s/policy.json .policy.json&&v .;then
chmod 700 .executor
rm -f executor.approved withdrawn.json
for f in executor policy.json;do mv .$f $f;done
./executor install-root $o
else
rm -f .executor .policy.json
v ""||{ logger digest;exit 1;}
fi
exec ./executor control $a $o
