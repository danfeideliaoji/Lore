import { storageKey } from './storage-key.mjs';
const fieldsOf = entry => ({ name:entry.name??'', keys:entry.keys??null, secondary_keys:entry.secondary_keys??null, enabled:entry.enabled??null, constant:entry.constant??undefined, content:entry.content??'' });
const equalFields = (a,b) => JSON.stringify(fieldsOf(a))===JSON.stringify(fieldsOf(b));
const creationKey = storageKey('worldbook-create.v1');

export class WorldBookClient {
  constructor({request,confirmDiscard=()=>true,canSave=()=>true,onSaved=async()=>{},storage=globalThis.localStorage,uuid=()=>globalThis.crypto.randomUUID()}){
    this.request=request;this.confirmDiscard=confirmDiscard;this.canSave=canSave;this.onSaved=onSaved;
    this.listeners=new Set();this.serial=0;this.disposed=false;
    this.storage=storage;this.uuid=uuid;
    this.value={open:false,storyId:'',books:[],book:null,page:null,query:'',offset:0,entry:null,draft:null,dirty:false,working:false,stale:false,error:'',status:'',conflict:false,creating:false,creationId:'',pendingCreation:null};
  }
  snapshot(){return structuredClone(this.value);}
  subscribe(fn){this.listeners.add(fn);fn(this.snapshot());return()=>this.listeners.delete(fn);}
  emit(){if(!this.disposed)for(const fn of this.listeners)fn(this.snapshot());}
  query(extra={}){return new URLSearchParams({story_id:this.value.storyId,scope:this.value.book?.scope||'current',book_id:this.value.book?.book_id||'',...extra}).toString();}
  active(token){return !this.disposed&&token===this.serial&&this.value.open;}
  async run(action){
    if(this.disposed||this.value.working)return false;
    const token=++this.serial;this.value.working=true;this.value.error='';this.value.conflict=false;this.emit();
    try{return await action(token);}catch(error){if(this.active(token)){this.value.error=error.message;this.value.conflict=error.status===409;}return false;}
    finally{if(this.active(token)){this.value.working=false;this.emit();}}
  }
  async open(storyId){
    if(this.value.open)return true;
    this.value={...this.value,open:true,storyId,books:[],book:null,page:null,query:'',offset:0,entry:null,draft:null,dirty:false,stale:false,creating:false,creationId:'',pendingCreation:null,status:'正在读取世界书…'};
    return this.run(async token=>{
      const catalog=await this.request('/api/worldbooks?'+new URLSearchParams({story_id:storyId}));if(!this.active(token))return false;
      if(!Array.isArray(catalog.books)||catalog.story_id!==storyId)throw Error('世界书列表版本不一致，请重新打开。');
      this.value.books=catalog.books;
      const pending=this.readPending();
      const pendingBook=pending?.story_id===storyId?catalog.books.find(book=>book.book_id===pending.book_id&&book.scope===pending.scope):null;
      const choice=pendingBook||catalog.books.find(book=>book.current)||catalog.books[0];
      if(choice){
        this.value.book=choice;await this.readPage(token);
        if(!this.active(token))return false;
        if(pendingBook){this.value.creating=true;this.value.creationId=pending.request_id;this.value.pendingCreation=pending;this.value.draft=fieldsOf(pending);this.value.dirty=true;this.value.formVersion=(this.value.formVersion||0)+1;this.value.status='上次新增结果待确认，请点击“确认上次新增”。';}
      }else this.value.status='尚无世界书。请先导入带世界书的角色卡，或在作品的“角色与世界”中绑定已有世界书。';
      return true;
    });
  }
  discardAllowed(){return !this.value.dirty||this.confirmDiscard('有尚未保存的条目修改。放弃这些修改吗？');}
  async chooseBook(book){
    if(this.value.working||this.value.stale||!this.discardAllowed())return false;
    return this.run(async token=>{this.value.book=book;this.value.query='';this.value.offset=0;this.value.page=null;this.value.entry=null;this.value.draft=null;this.value.dirty=false;this.value.creating=false;this.value.pendingCreation=null;return this.readPage(token);});
  }
  async readPage(token,query=this.value.query,offset=this.value.offset){
    const page=await this.request('/api/worldbook?'+this.query({q:query,offset:String(offset),limit:'30'}));
    if(!this.active(token))return false;
    if(!Array.isArray(page.entries))throw Error('无法读取条目列表。');
    this.value.page=page;this.value.query=query;this.value.offset=offset;
    this.value.book.entry_count=page.entry_count;
    this.value.books=this.value.books.map(book=>book.book_id===this.value.book.book_id&&book.scope===this.value.book.scope?{...book,entry_count:page.entry_count}:book);
    this.value.status=`${page.entry_count} 条设定 · 找到 ${page.total} 条`;return true;
  }
  async search(query,offset=0){
    if(this.value.working||this.value.stale||!this.value.book)return false;
    return this.run(async token=>this.readPage(token,query,offset));
  }
  async select(index){
    if(this.value.working||this.value.stale||!this.value.book)return false;
    if(this.value.entry?.index===index)return true;
    if(!this.discardAllowed())return false;
    return this.run(async token=>{
      const entry=await this.request(`/api/worldbook/entries/${index}?`+this.query());if(!this.active(token))return false;
      if(entry.index!==index||!entry.revision)throw Error('条目身份或版本无效。');
      this.accept(entry);this.value.status='编辑后保存，下一次行动会读取更新。';return true;
    });
  }
  accept(entry){this.value.entry=entry;this.value.draft=fieldsOf(entry);this.value.dirty=false;this.value.conflict=false;this.value.creating=false;this.value.creationId='';this.value.pendingCreation=null;this.value.formVersion=(this.value.formVersion||0)+1;}
  setField(name,value){
    if(this.disposed||this.value.working||this.value.stale||this.value.pendingCreation||!this.value.draft||!Object.hasOwn(this.value.draft,name))return;
    this.value.draft[name]=structuredClone(value);this.value.dirty=this.value.creating||!equalFields(this.value.entry,this.value.draft);this.emit();
  }
  async reloadEntry(){
    if(this.value.working||this.value.stale||!this.value.entry||!this.discardAllowed())return false;
    return this.run(async token=>{const entry=await this.request(`/api/worldbook/entries/${this.value.entry.index}?`+this.query());if(!this.active(token))return false;this.accept(entry);this.value.status='已重新读取条目。';return true;});
  }
  async save(){
    if(this.value.creating)return this.saveCreation();
    if(this.value.working||this.value.stale||!this.value.entry||!this.value.dirty)return false;
    if(!this.canSave()){this.value.error='请先确认故事连接正常，等待当前行动结束后保存。';this.emit();return false;}
    const candidate=structuredClone(this.value.draft),original=this.value.entry;
    const body={...candidate,story_id:this.value.storyId,scope:this.value.book.scope,book_id:this.value.book.book_id,revision:original.revision};
    return this.run(async token=>{
      let saved;
      try{saved=await this.request(`/api/worldbook/entries/${original.index}`,{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});}
      catch(error){
        if(!this.active(token))return false;
        if(error.status===409||error.status===400||error.status===404||error.status===507){throw error;}
        // A failed response is unknown; confirm only from an exact readback.
        try{const current=await this.request(`/api/worldbook/entries/${original.index}?`+this.query());if(equalFields(current,candidate))saved=current;}
        catch{/* Keep the original draft/version for another explicit attempt. */}
        if(!saved)throw Error('保存结果尚未确认。草稿已保留，请重新读取检查或重试保存。');
      }
      if(!this.active(token))return false;
      if(saved.index!==original.index||!saved.revision||!equalFields(saved,candidate))throw Error('保存响应与草稿不一致，请检查当前条目。');
      this.accept(saved);this.value.error='';this.value.status='条目已保存，下一次行动会读取更新。';
      // Failure to refresh the LIST must not undo an already confirmed save.
      try{await this.readPage(token);}catch{this.value.error='条目已保存，但列表刷新失败。稍后重新搜索即可。';}
      if(this.active(token)){this.value.status='条目已保存，下一次行动会读取更新。';await this.onSaved();}
      return true;
    });
  }
  readPending(){
    try{
      const saved=JSON.parse(this.storage?.getItem(creationKey));
      if(saved&&typeof saved.story_id==='string'&&typeof saved.book_id==='string'&&['current','library'].includes(saved.scope)&&typeof saved.request_id==='string'&&/^[A-Za-z0-9_-]{1,128}$/.test(saved.request_id)&&typeof saved.name==='string'&&typeof saved.content==='string'&&saved.content.length<=4*1024*1024&&[saved.keys,saved.secondary_keys].every(value=>value===null||Array.isArray(value)&&value.every(item=>typeof item==='string'))&&(saved.enabled===null||typeof saved.enabled==='boolean')&&(saved.constant===undefined||typeof saved.constant==='boolean'))return saved;
    }catch{/* No usable recovery record. */}
    return null;
  }
  beginNew(){
    if(this.disposed||this.value.working||this.value.stale||!this.value.book||!this.discardAllowed())return false;
    const pending=this.readPending();
    if(this.value.pendingCreation||pending?.story_id===this.value.storyId){this.value.error='还有未确认的新增。请关闭后重新打开世界书，先确认上次新增。';this.emit();return false;}
    this.value.creating=true;this.value.creationId=this.uuid();this.value.entry=null;
    this.value.draft={name:'',keys:[],secondary_keys:[],enabled:true,constant:undefined,content:''};this.value.dirty=true;this.value.error='';
    this.value.formVersion=(this.value.formVersion||0)+1;this.value.status='填写名称、触发词和正文，保存后下一轮生效。';this.emit();return true;
  }
  cancelNew(){
    if(this.value.working||this.value.pendingCreation||!this.value.creating||!this.discardAllowed())return false;
    this.value.creating=false;this.value.creationId='';this.value.entry=null;this.value.draft=null;this.value.dirty=false;this.value.status='已取消新增。';this.emit();return true;
  }
  async saveCreation(){
    if(this.value.working||this.value.stale||!this.value.creating||!this.value.draft||!this.value.book)return false;
    if(!this.canSave()){this.value.error='请先确认故事连接正常，等待当前行动结束后保存。';this.emit();return false;}
    if(!this.value.draft.name.trim()||!this.value.draft.content.trim()){this.value.error='请填写条目名称和设定正文。';this.emit();return false;}
    const body=this.value.pendingCreation||{...structuredClone(this.value.draft),story_id:this.value.storyId,scope:this.value.book.scope,book_id:this.value.book.book_id,request_id:this.value.creationId};
    const recovering=Boolean(this.value.pendingCreation);
    return this.run(async token=>{
      try{if(!this.storage)throw Error('unavailable');this.storage.setItem(creationKey,JSON.stringify(body));}
      catch{throw Error('无法保存新增请求，请允许浏览器本地存储后再保存。');}
      this.value.pendingCreation=body;
      const lookup=()=>this.request(`/api/worldbook/entry-requests/${encodeURIComponent(body.request_id)}?`+this.query());
      let saved;
      if(recovering){try{saved=await lookup();}catch{/* Explicit retry keeps the same identity and fields. */}}
      if(!saved){
        try{saved=await this.request('/api/worldbook/entries',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)});}
        catch(error){
          if(!this.active(token))return false;
          try{saved=await lookup();}catch{/* Preserve the frozen request for confirmation. */}
          if(!saved){
            if([400,404,507].includes(error.status)&&!recovering){this.value.pendingCreation=null;try{this.storage.removeItem(creationKey);}catch{}throw error;}
            throw Error('新增结果尚未确认，原请求已保留。请点击“确认上次新增”，不要另加一条。');
          }
        }
      }
      if(!this.active(token))return false;
      if(saved.request_id!==body.request_id||!Number.isInteger(saved.index)||!saved.revision||!equalFields(saved,body))throw Error('新增结果内容与草稿不同。请求与草稿已保留，请读取列表检查该条目。');
      this.accept(saved);
      try{const pending=this.readPending();if(pending?.request_id===body.request_id)this.storage.removeItem(creationKey);}catch{}
      try{await this.readPage(token,'',Math.floor(saved.index/30)*30);}catch{this.value.error='条目已新增，但列表刷新失败。请稍后重新搜索。';}
      if(this.active(token)){this.value.status='条目已新增，下一次行动会读取新设定。';await this.onSaved();}
      return true;
    });
  }
  changeStory(storyId){
    if(!this.value.open||this.value.storyId===storyId)return;
    ++this.serial;this.value.working=false;this.value.stale=true;this.value.error='故事已切换。草稿保留，请关闭并重新打开世界书后处理。';this.emit();
  }
  close(){if(this.value.working||!this.discardAllowed())return false;++this.serial;this.value.open=false;this.emit();return true;}
  dispose(){++this.serial;this.disposed=true;this.listeners.clear();}
}
