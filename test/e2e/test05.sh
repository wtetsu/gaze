#! /bin/sh

# Restart mode must not leave grandchild processes (e.g. a binary launched by "go run") behind

gaze="${1:-gaze}"

dir=$(cd $(dirname $0); pwd)
filedir=$dir/files/tree

cd $dir
rm -f test.log heartbeat.log pids.log

cleanup() {
  for p in $(sort -u pids.log 2>/dev/null); do
    kill -9 $p 2>/dev/null || taskkill //F //PID $p >/dev/null 2>&1
  done
  git checkout -- files
}

# Count processes which wrote a heartbeat during the last second
alive() {
  : > heartbeat.log
  sleep 1
  sort -u heartbeat.log | wc -l
}

${gaze} -v -r -c "go run {{file}}" files/tree/heartbeat.go > test.log 2>&1 &
gazepid=$!

sleep 1
echo >> $filedir/heartbeat.go
sleep 5
echo >> $filedir/heartbeat.go
sleep 4

alive_restart=$(alive)

kill -TERM $gazepid
sleep 2
kill -KILL $gazepid 2>/dev/null
wait $gazepid

alive_stop=$(alive)
started=$(sort -u pids.log | wc -l)

cleanup

echo "started:${started} alive(after restart):${alive_restart} alive(after stop):${alive_stop}"

if [ $started -ne 2 ] || [ $alive_restart -ne 1 ] || [ $alive_stop -ne 0 ]; then
  echo "Failed"
  exit 1
fi

echo "OK"
exit 0
