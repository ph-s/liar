local api = import 'liar/api.libsonnet';
{
  when(req):: std.native('request')(),
  later(req):: std.native('time.nw')(),
}
