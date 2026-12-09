namespace go demo

struct Item {
    1: required string id
    2: required string name
}

struct PingResponse {
    1: required string message
    2: required string request_id
}

service DemoService {
    PingResponse Ping()
    Item Create(1: string name)
    Item Get(1: string id)
    list<Item> List()
    Item Update(1: string id, 2: string name)
    void Delete(1: string id)
}
