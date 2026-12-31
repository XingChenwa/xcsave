import {test} from 'node:test';
import assert from 'node:assert/strict';
import {lanIssue,isLANConnectionError} from '../src/features/desktop/lan-errors.ts';

test('TCP read timeout is recognised separately from routing and permission failure',()=>{
    assert.equal(lanIssue('无法连接 PS5 控制通道：read tcp4 192.168.31.33:58286->192.168.31.125:1004: i/o timeout'),'read-timeout');
    assert.equal(lanIssue('dial tcp 192.168.1.3:1004: i/o timeout'),'timeout');
    assert.equal(lanIssue('sendto: no route to host'),'unreachable');
    assert.equal(lanIssue('socket: permission denied'),'permission');
    assert.equal(isLANConnectionError('无法访问目标主机'),true);
    for(const text of ['HTTP 500: upstream timeout','account authorization expired','checksum mismatch'])assert.equal(isLANConnectionError(text),false);
});
