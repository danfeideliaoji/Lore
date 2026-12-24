import test from 'node:test';
import assert from 'node:assert/strict';
import { projectDeleteConfirmation } from '../assets/project-delete-dialog.mjs';

test('deletion confirmation names the actual work, warns about drafts and defaults to keeping it',async()=>{
 const nodes=new Map();const get=id=>{if(!nodes.has(id))nodes.set(id,{open:false,showModal(){this.open=true},close(){this.open=false},focus(){this.focused=true}});return nodes.get(id)};
 const confirm=projectDeleteConfirmation({getElementById:get});
 const pending=confirm({document:{title:'作品甲',primary_character:{name:'<script>文本角色</script>'}},dirty:true});
 assert.match(get('projectDeleteName').textContent,/作品甲/);assert.match(get('projectDeleteName').textContent,/<script>/);
 assert.equal(get('projectDeleteDraftWarning').hidden,false);assert.ok(get('keepProjectBtn').focused);
 get('keepProjectBtn').onclick();assert.equal(await pending,false);
 const second=confirm({document:{title:'作品乙'},dirty:false});get('confirmProjectDeleteBtn').onclick();assert.equal(await second,true);
 const third=confirm({document:{title:'作品丙'},dirty:false});let canceled=false;get('projectDeleteDialog').oncancel({preventDefault(){canceled=true}});assert.equal(await third,false);assert.ok(canceled);
});
