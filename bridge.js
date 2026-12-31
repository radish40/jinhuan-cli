async (origin, op, path, arg) => {
  if (location.origin !== origin) return {error:'请在独立窗口完成登录并回到尽欢'}
  const ok = data => ({status:200,data})
  try {
    if (op === 'panel') {
      document.title = '尽欢 CLI · 已连接'
      document.body.replaceChildren()
      document.body.style.cssText = 'background:#0d171d;color:#9cecd5;font:18px system-ui;padding:12vw'
      const title = document.createElement('h1')
      title.textContent = '尽欢 CLI 已连接'
      document.body.append(title, '请回到终端聊天。此窗口可以最小化，关闭后会断开连接。')
      return ok(true)
    }
    if (op === 'unsubscribe') {
      window.jh?.socket?.close()
      window.jh = null
      return ok(true)
    }
    if (op === 'subscribe') {
      window.jh?.socket?.close()
      const state = window.jh = {live:false,dirty:false,group:arg.group}
      if (arg.cursor == null) return ok(false)
      const ws = state.socket = new WebSocket(origin.replace(/^http/,'ws')+'/api/chat/ws')
      ws.onopen = () => ws.send(JSON.stringify({...arg,type:'subscribe',mode:'live'}))
      ws.onmessage = event => {
        const {type} = JSON.parse(event.data)
        if (['disabled','resync','revoked','reset'].includes(type)) {state.dirty=true;ws.close();return}
        if (['batch','notify','ready'].includes(type)) state.live=true
        if (type !== 'ready') state.dirty=true
      }
      ws.onclose = () => {state.live=false;state.dirty=true}
      return ok(true)
    }
    if (op === 'state') {
      const s = window.jh || {}
      if (arg && s.group !== arg) return ok({live:false,dirty:false})
      const result = {live:!!s.live,dirty:!!s.dirty}
      s.dirty=false
      return ok(result)
    }
    let body, headers={}
    if (op==='upload') {
      const bytes = Uint8Array.from(atob(arg.file), c=>c.charCodeAt(0))
      const blob = new Blob([bytes])
      let w=0,h=0
      if(!arg.name&&!arg.video){
        const bitmap=await createImageBitmap(blob)
        w=bitmap.width;h=bitmap.height
        bitmap.close()
      }
      const form = new FormData()
      form.set('file',blob,arg.name||(arg.video?'video':'image'))
      if(arg.name)form.set('as','file')
      form.set('for',arg.dm?'dm':'chat')
      form.set('nonce',arg.nonce)
      const res = await fetch(path,{method:'POST',body:form,redirect:'error',signal:AbortSignal.timeout(35000)})
      const data = await res.json()
      if (!res.ok || !data.key) return {error:data.error || '图片上传失败'}
      return ok({key:data.key,w,h})
    }
    const write=['POST','DELETE','PATCH','PUT'].includes(op)
    if (write) {body=JSON.stringify(arg);headers['Content-Type']='application/json'}
    const res=await fetch(path,{method:write?op:'GET',body,headers,cache:'no-store',redirect:'error',signal:AbortSignal.timeout(20000)})
    if (!res.ok) {
      const data = await res.json().catch(()=>({}))
      return {status:res.status,error:typeof data.error==='string'?data.error:'请求失败 HTTP '+res.status}
    }
    if (op==='raw'||op==='image') {
      const blob=await res.blob()
      if(blob.size>20*1024*1024)return {error:'文件超过 20 MB'}
      // Canvas encoding flattens animation. Pass original GIF bytes to Go.
      if(op==='raw'||(await blob.slice(0,3).text())==='GIF'){
        const data=await new Promise((resolve,reject)=>{
          const reader=new FileReader()
          reader.onerror=reject
          reader.onload=()=>resolve(reader.result.split(',')[1])
          reader.readAsDataURL(blob)
        })
        return ok(op==='raw'?data:{data})
      }
      const bitmap=await createImageBitmap(blob)
      const scale=Math.min(1,1280/bitmap.width,1280/bitmap.height)
      const info=bitmap.width+'×'+bitmap.height+'  ·  '+blob.type.split('/').pop().toUpperCase()+'  ·  '+Math.ceil(blob.size/1024)+' KB'
      const canvas=document.createElement('canvas')
      canvas.width=Math.max(1,Math.round(bitmap.width*scale))
      canvas.height=Math.max(1,Math.round(bitmap.height*scale))
      const ctx=canvas.getContext('2d')
      ctx.fillStyle='#101820'
      ctx.fillRect(0,0,canvas.width,canvas.height)
      ctx.drawImage(bitmap,0,0,canvas.width,canvas.height)
      bitmap.close()
      return ok({data:canvas.toDataURL('image/png').split(',')[1],info})
    }
    return ok(await res.json())
  } catch { return {error:op==='image'?'图片无法读取或格式不支持':'请求未完成，请检查网络与登录状态'} }
}
